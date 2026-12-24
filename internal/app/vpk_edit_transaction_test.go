package app

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"testing/synctest"
	"time"
)

func editTestWrite(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func editTestBytes(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if want == "" {
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("file should not exist: %s (err=%v)", path, err)
		}
		return
	}
	if err != nil || string(got) != want {
		t.Fatalf("%s: got %q (%v), want %q", path, got, err, want)
	}
}

func editTestNoStaging(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if isEditTransactionDir(e.Name()) {
			children, err := os.ReadDir(filepath.Join(dir, e.Name()))
			t.Fatalf("transaction leaked: %s (%v, %v)", e.Name(), children, err)
		}
	}
}

func editTestFixture(t *testing.T, existing bool) (string, editSidecars) {
	t.Helper()
	vpk := filepath.Join(t.TempDir(), "霧港 1.2.vpk")
	editTestWrite(t, vpk, "archive")
	if existing {
		editTestWrite(t, sidecarPath(vpk, ".meta"), "old metadata")
		editTestWrite(t, sidecarPath(vpk, ".jpg"), "old image")
	}
	s, err := captureEditSidecars(vpk)
	if err != nil {
		t.Fatal(err)
	}
	return vpk, s
}

func TestEditTransactionCommit(t *testing.T) {
	for _, tc := range []struct {
		name, ext, meta, jpg, png string
		existing, writeMeta       bool
	}{
		{"create", ".png", "new metadata", "", "new image", false, true},
		{"create jpg", ".jpg", "new metadata", "new image", "", false, true},
		{"create meta", "", "new metadata", "", "", false, true},
		{"same extension", ".jpg", "new metadata", "new image", "", true, true},
		{"format change", ".png", "new metadata", "", "new image", true, true},
		{"image only", ".png", "", "", "new image", false, false},
		{"keep metadata", ".jpg", "old metadata", "new image", "", true, false},
		{"keep image", "", "new metadata", "old image", "", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vpk, s := editTestFixture(t, tc.existing)
			var meta []byte
			if tc.writeMeta {
				meta = []byte("new metadata")
			}
			if err := commitEditSidecars(vpk, s, meta, tc.ext, []byte("new image")); err != nil {
				t.Fatal(err)
			}
			editTestBytes(t, vpk, "archive")
			editTestBytes(t, sidecarPath(vpk, ".meta"), tc.meta)
			editTestBytes(t, sidecarPath(vpk, ".jpg"), tc.jpg)
			editTestBytes(t, sidecarPath(vpk, ".png"), tc.png)
			editTestNoStaging(t, filepath.Dir(vpk))
		})
	}
}

func TestEditTransactionConflicts(t *testing.T) {
	t.Run("same size and timestamp but different contents", func(t *testing.T) {
		vpk, s := editTestFixture(t, true)
		path := sidecarPath(vpk, ".jpg")
		mtime := s.images[".jpg"].info.ModTime()
		editTestWrite(t, path, "different")
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
		if err := commitEditSidecars(vpk, s, []byte("changed"), ".png", []byte("new")); err == nil {
			t.Fatal("accepted a stale image")
		}
		editTestBytes(t, path, "different")
		editTestBytes(t, sidecarPath(vpk, ".meta"), "old metadata")
		editTestNoStaging(t, filepath.Dir(vpk))
	})
	t.Run("ambiguous images", func(t *testing.T) {
		vpk, _ := editTestFixture(t, true)
		editTestWrite(t, sidecarPath(vpk, ".png"), "unrelated")
		s, err := captureEditSidecars(vpk)
		if err != nil {
			t.Fatal(err)
		}
		if err := commitEditSidecars(vpk, s, nil, ".gif", []byte("new")); err == nil {
			t.Fatal("replaced one of multiple images")
		}
		if err := commitEditSidecars(vpk, s, []byte("new"), "", nil); err != nil {
			t.Fatal(err)
		}
		editTestBytes(t, sidecarPath(vpk, ".meta"), "new")
		editTestBytes(t, sidecarPath(vpk, ".jpg"), "old image")
		editTestBytes(t, sidecarPath(vpk, ".png"), "unrelated")
	})
	t.Run("read-only image", func(t *testing.T) {
		vpk, _ := editTestFixture(t, true)
		img := sidecarPath(vpk, ".jpg")
		if err := os.Chmod(img, 0400); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(img, 0600) })
		s, err := captureEditSidecars(vpk)
		if err != nil {
			t.Fatal(err)
		}
		if err := commitEditSidecars(vpk, s, []byte("new"), ".gif", []byte("changed")); err == nil {
			t.Fatal("replaced a read-only image")
		}
		editTestBytes(t, img, "old image")
		editTestBytes(t, sidecarPath(vpk, ".meta"), "old metadata")
		editTestNoStaging(t, filepath.Dir(vpk))
	})
	t.Run("disallow VPK or arbitrary extension", func(t *testing.T) {
		vpk, s := editTestFixture(t, true)
		for _, ext := range []string{".vpk", ".meta", ".png/../notes.txt"} {
			if err := commitEditSidecars(vpk, s, []byte("changed"), ext, []byte("new")); err == nil {
				t.Fatalf("accepted %s", ext)
			}
		}
		editTestBytes(t, vpk, "archive")
		editTestBytes(t, sidecarPath(vpk, ".meta"), "old metadata")
	})
}

func stageTestEdit(t *testing.T, vpk string, s editSidecars) *editTransaction {
	t.Helper()
	root, err := os.OpenRoot(filepath.Dir(vpk))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	tx := &editTransaction{root: root, VPK: filepath.Base(vpk), Directory: editDirPrefix + rand.Text(), Identity: s.vpk}
	if err := root.Mkdir(tx.Directory, 0700); err != nil {
		t.Fatal(err)
	}
	if err := tx.prepare(s, []byte("new metadata"), ".png", []byte("new image")); err != nil {
		t.Fatal(err)
	}
	return tx
}

func TestEditTransactionRecovery(t *testing.T) {
	for _, tc := range []struct {
		name                string
		existing, committed bool
	}{
		{"replace interrupted", true, false},
		{"create interrupted", false, false},
		{"committed before cleanup", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vpk, s := editTestFixture(t, tc.existing)
			tx := stageTestEdit(t, vpk, s)
			if err := tx.publish(); err != nil {
				t.Fatal(err)
			}
			if !tc.committed {
				// Recreate the exact state after both renames, before the commit point.
				if err := commitMCPModMove(tx.root, tx.path("committed"), tx.path("pending")); err != nil {
					t.Fatal(err)
				}
			}
			tx.root.Close()
			for range 2 {
				if err := recoverEditTransactions(filepath.Dir(vpk)); err != nil {
					t.Fatal(err)
				}
			}
			wantMeta, wantJPG, wantPNG := "", "", ""
			if tc.committed {
				wantMeta, wantPNG = "new metadata", "new image"
			} else if tc.existing {
				wantMeta, wantJPG = "old metadata", "old image"
			}
			editTestBytes(t, vpk, "archive")
			editTestBytes(t, sidecarPath(vpk, ".meta"), wantMeta)
			editTestBytes(t, sidecarPath(vpk, ".jpg"), wantJPG)
			editTestBytes(t, sidecarPath(vpk, ".png"), wantPNG)
			editTestNoStaging(t, filepath.Dir(vpk))
		})
	}
}

func TestEditTransactionSecondPublishFailure(t *testing.T) {
	vpk, s := editTestFixture(t, true)
	tx := stageTestEdit(t, vpk, s)
	// Simulate another program claiming the image path between preparation
	// and publication. The metadata rename has already happened by then.
	editTestWrite(t, sidecarPath(vpk, ".png"), "unrelated image")
	if err := tx.finish(); err == nil {
		t.Fatal("overwrote an external file")
	}
	editTestBytes(t, sidecarPath(vpk, ".meta"), "old metadata")
	editTestBytes(t, sidecarPath(vpk, ".jpg"), "old image")
	editTestBytes(t, sidecarPath(vpk, ".png"), "unrelated image")
	editTestNoStaging(t, filepath.Dir(vpk))
}

func TestEditTransactionVPKChangedBeforeCommit(t *testing.T) {
	vpk, s := editTestFixture(t, true)
	tx := stageTestEdit(t, vpk, s)
	editTestWrite(t, vpk, "updated externally")
	if err := tx.finish(); err == nil {
		t.Fatal("committed a draft for a replaced VPK")
	}
	editTestBytes(t, vpk, "updated externally")
	editTestBytes(t, sidecarPath(vpk, ".meta"), "old metadata")
	editTestBytes(t, sidecarPath(vpk, ".jpg"), "old image")
	editTestBytes(t, sidecarPath(vpk, ".png"), "")
	editTestNoStaging(t, filepath.Dir(vpk))
}

func TestEditTransactionImageChangedDuringPublish(t *testing.T) {
	vpk, s := editTestFixture(t, true)
	tx := stageTestEdit(t, vpk, s)
	editTestWrite(t, sidecarPath(vpk, ".jpg"), "external update")
	if err := tx.finish(); err == nil {
		t.Fatal("overwrote a competing image change")
	}
	editTestBytes(t, sidecarPath(vpk, ".meta"), "old metadata")
	editTestBytes(t, sidecarPath(vpk, ".jpg"), "external update")
	editTestBytes(t, sidecarPath(vpk, ".png"), "")
	editTestNoStaging(t, filepath.Dir(vpk))
}

func TestEditTransactionScanRecovery(t *testing.T) {
	for _, dir := range []string{".", filepath.Join("disabled", "nested"), "workshop"} {
		t.Run(dir, func(t *testing.T) {
			app, root, _ := newWorkshopMoveTestApp(t, true)
			vpk := filepath.Join(root, dir, "custom.vpk")
			writeLocalScanVPK(t, vpk, "")
			const old = `{"workshop_id":"123456","title":"Old title"}`
			editTestWrite(t, sidecarPath(vpk, ".meta"), old)
			image := string(coverIOPNG(t, 20, 10))
			editTestWrite(t, sidecarPath(vpk, ".png"), image)
			s, err := captureEditSidecars(vpk)
			if err != nil {
				t.Fatal(err)
			}
			tx := stageTestEdit(t, vpk, s)
			// Stop after installing the new metadata and backing up the image.
			for _, move := range [][2]string{
				{sidecarPath(tx.VPK, ".meta"), tx.path("meta.old")},
				{tx.path("meta.new"), sidecarPath(tx.VPK, ".meta")},
				{sidecarPath(tx.VPK, ".png"), tx.path("image.old")},
			} {
				if err := commitMCPModMove(tx.root, move[0], move[1]); err != nil {
					t.Fatal(err)
				}
			}
			tx.root.Close()
			for range 2 {
				if err := app.ScanVPKFiles(); err != nil {
					t.Fatal(err)
				}
				files := app.GetVPKFiles()
				if len(files) != 1 || files[0].Title != "Old title" || files[0].WorkshopID != "123456" {
					t.Fatalf("scan returned partial edit: %+v", files)
				}
			}
			editTestBytes(t, sidecarPath(vpk, ".meta"), old)
			editTestBytes(t, sidecarPath(vpk, ".png"), image)
			editTestNoStaging(t, filepath.Dir(vpk))
		})
	}
}

func TestEditTransactionInterruptedStaging(t *testing.T) {
	vpk, _ := editTestFixture(t, true)
	root := filepath.Dir(vpk)
	dir := filepath.Join(root, editDirPrefix+rand.Text())
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(dir, "image.new")
	editTestWrite(t, partial, "partial")
	if err := recoverEditTransactions(root); err != nil {
		t.Fatal(err)
	}
	editTestBytes(t, partial, "partial") // No marker. Leave lookalikes untouched.
	editTestWrite(t, filepath.Join(dir, "staging"), filepath.Base(dir))
	editTestWrite(t, filepath.Join(dir, "preparing"), "{")
	backup := filepath.Join(dir, "meta.old")
	editTestWrite(t, backup, "unknown backup")
	if err := recoverEditTransactions(root); err == nil {
		t.Fatal("treated unrecognized backup as disposable")
	}
	editTestBytes(t, backup, "unknown backup")
	editTestBytes(t, partial, "partial")
	if err := os.Remove(backup); err != nil {
		t.Fatal(err)
	}
	if err := recoverEditTransactions(root); err != nil {
		t.Fatal(err)
	}
	editTestNoStaging(t, root)
	editTestBytes(t, sidecarPath(vpk, ".meta"), "old metadata")
	editTestBytes(t, sidecarPath(vpk, ".jpg"), "old image")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := recoverEditTransactions(root); err != nil {
		t.Fatal(err)
	}
	editTestNoStaging(t, root)
}

func TestEditTransactionDeferredRemoval(t *testing.T) {
	vpk, s := editTestFixture(t, false)
	tx := stageTestEdit(t, vpk, s)
	// Reproduce a "directory not empty" response until Windows releases
	// the last entry. The transaction must not delete the foreign entry.
	busy := filepath.Join(filepath.Dir(vpk), tx.path("busy"))
	editTestWrite(t, busy, "external")
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		timer := time.AfterFunc(15*time.Millisecond, func() {
			if err := os.Remove(busy); err != nil {
				t.Error(err)
			}
		})
		defer timer.Stop()
		if err := tx.finish(); err != nil {
			t.Fatal(err)
		}
		if wait := time.Since(start); wait < 15*time.Millisecond || wait > 150*time.Millisecond {
			t.Fatalf("unexpected retry time %s", wait)
		}
	})
	editTestBytes(t, sidecarPath(vpk, ".meta"), "new metadata")
	editTestBytes(t, sidecarPath(vpk, ".png"), "new image")
	editTestNoStaging(t, filepath.Dir(vpk))
}

func TestEditTransactionIgnoresDirectoryLinks(t *testing.T) {
	for _, kind := range []string{"symlink", "junction"} {
		t.Run(kind, func(t *testing.T) {
			app, root, _ := newWorkshopMoveTestApp(t, true)
			outside := t.TempDir()
			name := editDirPrefix + rand.Text()
			link := filepath.Join(root, name)
			editTestWrite(t, filepath.Join(outside, "staging"), name)
			editTestWrite(t, filepath.Join(outside, "image.new"), "external")
			if kind == "symlink" {
				if err := os.Symlink(outside, link); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			} else {
				if runtime.GOOS != "windows" {
					t.Skip("Windows-only directory junction")
				}
				if out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/j", link, outside).CombinedOutput(); err != nil {
					t.Skipf("junction unavailable: %v (%s)", err, out)
				}
				if _, err := os.Lstat(link); err != nil {
					t.Skipf("junction unavailable: %v", err)
				}
			}
			if err := app.ScanVPKFiles(); err != nil {
				t.Fatal(err)
			}
			if err := recoverEditTransactions(root); err != nil {
				t.Fatal(err)
			}
			editTestBytes(t, filepath.Join(outside, "image.new"), "external")
		})
	}
}

func TestEditTransactionRollbackRetainsBackup(t *testing.T) {
	vpk, s := editTestFixture(t, true)
	tx := stageTestEdit(t, vpk, s)
	if err := commitMCPModMove(tx.root, sidecarPath(tx.VPK, ".meta"), tx.path("meta.old")); err != nil {
		t.Fatal(err)
	}
	editTestWrite(t, sidecarPath(vpk, ".meta"), "foreign")
	if err := recoverEditTransactions(filepath.Dir(vpk)); err == nil {
		t.Fatal("overwrote an external change")
	}
	editTestBytes(t, filepath.Join(filepath.Dir(vpk), tx.path("meta.old")), "old metadata")
	editTestBytes(t, sidecarPath(vpk, ".meta"), "foreign")
	if err := os.Remove(sidecarPath(vpk, ".meta")); err != nil {
		t.Fatal(err)
	}
	if err := recoverEditTransactions(filepath.Dir(vpk)); err != nil {
		t.Fatal(err)
	}
	editTestBytes(t, sidecarPath(vpk, ".meta"), "old metadata")
	editTestNoStaging(t, filepath.Dir(vpk))
}

func TestEditTransactionRejectsMalformedJournal(t *testing.T) {
	vpk, s := editTestFixture(t, true)
	tx := stageTestEdit(t, vpk, s)
	tx.VPK = filepath.Join("..", "other.vpk")
	record, err := json.Marshal(tx)
	if err != nil {
		t.Fatal(err)
	}
	editTestWrite(t, filepath.Join(filepath.Dir(vpk), tx.path("pending")), string(record))
	if err := recoverEditTransactions(filepath.Dir(vpk)); err == nil {
		t.Fatal("accepted parent traversal")
	}
	editTestBytes(t, vpk, "archive")
	editTestBytes(t, sidecarPath(vpk, ".meta"), "old metadata")
	editTestBytes(t, sidecarPath(vpk, ".jpg"), "old image")
}
