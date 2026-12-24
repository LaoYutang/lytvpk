package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const editAddonURL = "https://steamcommunity.com/sharedfiles/filedetails/?id=345678"

func openEditFixture(t *testing.T, a *App, path string) VPKEditDraft {
	t.Helper()
	d, err := a.BeginVPKEdit(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.CloseVPKEdit(d.SessionID) })
	return d
}

func setupEditFixture(t *testing.T, name, url, meta string, automatic bool) (*App, string) {
	t.Helper()
	a, root, _ := newWorkshopMoveTestApp(t, automatic)
	a.configDir = t.TempDir()
	a.workshopUpdateCheckEnabled = true
	path := filepath.Join(root, name)
	writeLocalScanVPK(t, path, url)
	if meta != "" {
		if err := os.WriteFile(GetMetaFilePath(path), []byte(meta), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	return a, path
}

func readEditFixture(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func savedEditFixture(t *testing.T, path string) *WorkshopMeta {
	t.Helper()
	meta, err := LoadWorkshopMeta(path)
	if err != nil || meta == nil {
		t.Fatalf("missing meta: %v", err)
	}
	return meta
}

func TestVPKEditDraftCancelAndMove(t *testing.T) {
	a, path := setupEditFixture(t, "workshop/234567.vpk", editAddonURL, "", false)
	original := readEditFixture(t, path)
	d := openEditFixture(t, a, path)
	if d.HasMeta || d.IDSource != "vpk" || d.WorkshopID != "345678" || d.Title != "" {
		t.Fatalf("draft: %+v", d)
	}
	selected := selectEditFixture(t, a.vpkEdits.active[d.SessionID].images, "anim.gif", editGIF(t))
	if _, err := a.QueryVPKEditWorkshop(d.SessionID, "-1"); err == nil {
		t.Fatal("accepted invalid ID")
	}
	a.CloseVPKEdit(d.SessionID)
	if err := a.SaveVPKEdit(d.SessionID, map[string]string{"title": "cancelled"}, selected.ID); !errors.Is(err, errEditExpired) {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Fatal("cancelled draft left sidecars", files)
	}
	d = openEditFixture(t, a, path)
	gif := editGIF(t)
	selected = selectEditFixture(t, a.vpkEdits.active[d.SessionID].images, "test.gif", gif)
	if err := a.SaveVPKEdit(d.SessionID, map[string]string{"workshopId": "", "title": "自定义", "description": "手填说明"}, selected.ID); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(readEditFixture(t, GetMetaFilePath(path)), []byte(`"author"`)) {
		t.Fatal("editing a new MOD introduced an author field or flag")
	}
	if !bytes.Equal(original, readEditFixture(t, path)) || !bytes.Equal(gif, readEditFixture(t, sidecarPath(path, ".gif"))) {
		t.Fatal("changed VPK or GIF")
	}
	if meta := savedEditFixture(t, path); meta.WorkshopID != "" || meta.TrackingStartedAt != "" || meta.DownloadedAt != "" {
		t.Fatalf("local file tracked: %+v", meta)
	}
	if len(a.pendingWorkshopUpdates(&UpdateCheckResult{}, nil)) != 0 {
		t.Fatal("local file queued")
	}
	result, err := a.MoveWorkshopFilesToAddons([]string{path})
	if err != nil || result.SuccessCount != 1 {
		t.Fatalf("move: %+v %v", result, err)
	}
	moved, err := a.RenameVPKFile(filepath.Join(a.rootDir, filepath.Base(path)), "renamed.vpk")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ToggleVPKFile(moved); err != nil {
		t.Fatal(err)
	}
	moved = filepath.Join(a.rootDir, "disabled", "renamed.vpk")
	if !bytes.Equal(gif, readEditFixture(t, sidecarPath(moved, ".gif"))) {
		t.Fatal("moved GIF")
	}
	a.vpkCache.Clear()
	for range 2 {
		if err := a.ScanVPKFiles(); err != nil {
			t.Fatal(err)
		}
		files := a.GetVPKFiles()
		if len(files) != 1 || files[0].Path != moved || files[0].WorkshopID != "" || files[0].Title != "自定义" || files[0].Author != "" || files[0].Desc != "手填说明" {
			t.Fatalf("rescan: %+v", files)
		}
		if d := openEditFixture(t, a, moved); d.WorkshopID != "" || d.ImageName != "renamed.gif" {
			t.Fatalf("resurrected ID: %+v", d)
		}
	}
}

func TestVPKEditPreservesFieldsAndAutomaticSetting(t *testing.T) {
	const raw = `{"workshop_id":"123456","title":"工坊标题","author":"工坊作者","description":"说明","downloaded_at":"2025-10-19T01:02:03Z","installed_time_updated":"2025-10-18T01:02:03Z","extension":{"value":9007199254740993}}`
	a, path := setupEditFixture(t, "item.vpk", editAddonURL, raw, false)
	if file := a.GetVPKFiles()[0]; file.Title != "Archive title" || file.Author == "工坊作者" {
		t.Fatal("legacy fields applied")
	}
	d := openEditFixture(t, a, path)
	if d.IDSource != "meta" || d.WorkshopID != "123456" || d.Title != "工坊标题" || d.Description != "说明" {
		t.Fatalf("%+v", d)
	}
	// Simulate a concurrent update check before confirming the draft.
	if err := UpdateWorkshopMetaTimeUpdated(path, "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveVPKEdit(d.SessionID, map[string]string{"title": "自选标题", "workshopId": "123456"}, ""); err != nil {
		t.Fatal(err)
	}
	m := savedEditFixture(t, path)
	if m.TrackingStartedAt != "" || m.DownloadedAt != "2025-10-19T01:02:03Z" || m.InstalledTimeUpdated != "2025-10-18T01:02:03Z" || m.Author != "工坊作者" || m.TimeUpdated != "2026-01-01T00:00:00Z" {
		t.Fatalf("changed installation: %+v", m)
	}
	if !bytes.Contains(readEditFixture(t, GetMetaFilePath(path)), []byte("9007199254740993")) {
		t.Fatal("lost unknown data")
	}
	if f := a.GetVPKFiles()[0]; f.Title != "自选标题" || f.Author == "工坊作者" || f.Desc == "说明" || f.HasUpdate {
		t.Fatalf("manual priority: %+v", f)
	}
	a.workshopMetaEnabled = true
	a.vpkCache.Clear()
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	if f := a.GetVPKFiles()[0]; f.Title != "自选标题" || f.Author != "工坊作者" || !f.HasUpdate {
		t.Fatalf("normal meta: %+v", f)
	}
}

func TestVPKEditAuthorIsPrivateAndPreserved(t *testing.T) {
	for _, flag := range []string{"true", "false"} {
		t.Run(flag, func(t *testing.T) {
			// This was a valid record from the initial test version. Preserve
			// the raw creator and its exact presence/value even on a rebind.
			const author = "76561198100387245"
			const since = "2026-01-05T17:30:16.123Z"
			raw := `{"workshop_id":"2396847377","author":"` + author + `","tracking_started_at":"` + since + `","lytvpk_manual":{"author":` + flag + `,"extra":912345678901234567}}`
			a, path := setupEditFixture(t, "1.vpk", "", raw, false)
			d := openEditFixture(t, a, path)
			payload, err := json.Marshal(d)
			if err != nil || bytes.Contains(payload, []byte("author")) || bytes.Contains(payload, []byte(author)) {
				t.Fatalf("editor leaked author: %s (%v)", payload, err)
			}
			if err := a.SaveVPKEdit(d.SessionID, map[string]string{"title": "unexpected", "author": ""}, ""); err == nil {
				t.Fatal("accepted legacy edit payload")
			}
			if string(readEditFixture(t, GetMetaFilePath(path))) != raw {
				t.Fatal("failed author edit wrote to disk")
			}
			if err := UpdateWorkshopMetaTimeUpdated(path, "2026-01-05T17:30:17Z"); err != nil {
				t.Fatal(err)
			}
			for i, patch := range []map[string]string{{"title": "本地标题", "description": "说明"}, {"workshopId": "445566"}, {"workshopId": ""}} {
				d = openEditFixture(t, a, path)
				if err := a.SaveVPKEdit(d.SessionID, patch, ""); err != nil {
					t.Fatal(err)
				}
				var stored struct {
					Author   string                     `json:"author"`
					Flags    map[string]json.RawMessage `json:"lytvpk_manual"`
					Tracking string                     `json:"tracking_started_at"`
				}
				if err := json.Unmarshal(readEditFixture(t, GetMetaFilePath(path)), &stored); err != nil {
					t.Fatal(err)
				}
				if stored.Author != author || string(stored.Flags["author"]) != flag || string(stored.Flags["extra"]) != "912345678901234567" {
					t.Fatalf("altered unrelated fields: %+v", stored)
				}
				if i == 0 && stored.Tracking != since {
					t.Fatal("text edit reset tracking")
				}
				if got := a.GetVPKFiles()[0].Author; (got == author) != (flag == "true") {
					t.Fatalf("changed local detail author: %q", got)
				}
			}
		})
	}
}

func TestVPKEditTrackRebindAndInstall(t *testing.T) {
	a, path := setupEditFixture(t, "item.vpk", editAddonURL, "", true)
	save := func(patch map[string]string) *WorkshopMeta {
		d := openEditFixture(t, a, path)
		if err := a.SaveVPKEdit(d.SessionID, patch, ""); err != nil {
			t.Fatal(err)
		}
		return savedEditFixture(t, path)
	}
	before := time.Now()
	m := save(map[string]string{"workshopId": "345678", "title": "手动标题"})
	started, valid := modUpdateBaseline(m)
	if !valid || started.Before(before) || started.After(time.Now()) || m.DownloadedAt != "" || m.TimeUpdated != "" || m.InstalledTimeUpdated != "" {
		t.Fatalf("tracking: %+v", m)
	}
	check := func(id string, when time.Time, want int) {
		var result UpdateCheckResult
		files := a.pendingWorkshopUpdates(&result, nil)
		if len(files[id]) != 1 {
			t.Fatalf("pending: %v", files)
		}
		a.compareModUpdateFiles(nil, &result, files[id], workshopUpdateStatus{result: 1, updated: when})
		if result.TotalUpdates != want {
			t.Fatalf("time %v result %+v", when, result)
		}
	}
	check("345678", started.Add(-time.Hour), 0)
	check("345678", started, 0)
	check("345678", started.Add(time.Hour), 1)
	if after := save(map[string]string{"description": "手动描述"}); after.TrackingStartedAt != m.TrackingStartedAt {
		t.Fatal("tracking reset")
	}
	old := pendingModUpdate(path, savedEditFixture(t, path))
	m = save(map[string]string{"workshopId": "567890"})
	if m.TrackingStartedAt == "" || m.TrackingStartedAt == old.TrackingStartedAt || m.TimeUpdated != "" || m.DownloadedAt != "" {
		t.Fatalf("rebind: %+v", m)
	}
	check("567890", time.Now().Add(time.Hour), 1)
	snapshot, err := a.GetModUpdateSnapshot()
	if err != nil || len(snapshot.Items) != 1 {
		t.Fatalf("snapshot: %+v %v", snapshot, err)
	}
	target := snapshot.Items[0].ModUpdateTarget
	if target.TrackingStartedAt != m.TrackingStartedAt || target.DownloadedAt != "" {
		t.Fatal(target)
	}
	task := &DownloadTask{WorkshopID: target.WorkshopID, Title: "远程标题", rootDir: a.rootDir, UpdateAttempt: 1, UpdateTarget: &target}
	temp := filepath.Join(a.rootDir, "incoming.tmp")
	writeLocalScanVPK(t, temp, "")
	if err := a.installModUpdate(task, temp); err != nil {
		t.Fatal(err)
	}
	m = savedEditFixture(t, path)
	if m.DownloadedAt == "" || m.InstalledTimeUpdated != target.Version || m.TrackingStartedAt != "" || m.Title != "手动标题" || pendingModUpdate(path, m).Version != "" {
		t.Fatalf("install: %+v", m)
	}
	if bytes.Contains(readEditFixture(t, GetMetaFilePath(path)), []byte(`"author"`)) {
		t.Fatal("version tracking or installation added a missing author")
	}
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	m = save(map[string]string{"description": "修改说明"})
	if m.InstalledTimeUpdated != target.Version || m.TrackingStartedAt != "" {
		t.Fatal("lost installed version")
	}
	m = save(map[string]string{"workshopId": "345678"})
	if m.InstalledTimeUpdated != "" || m.DownloadedAt != "" || m.TimeUpdated != "" || m.TrackingStartedAt == "" {
		t.Fatal("inherited old installation")
	}
	m = save(map[string]string{"workshopId": ""})
	if m.TrackingStartedAt != "" || m.WorkshopID != "" || len(a.pendingWorkshopUpdates(&UpdateCheckResult{}, nil)) != 0 {
		t.Fatal("tracking continued")
	}
}

func TestVPKEditFailureDoesNotWrite(t *testing.T) {
	a, path := setupEditFixture(t, "item.vpk", "", `{"title":"before"}`, true)
	original := readEditFixture(t, GetMetaFilePath(path))
	for _, patch := range []map[string]string{{"workshopId": "bad"}, {"installed_time_updated": "bad"}, {"description": "bad\x00input"}, {"author": "新作者", "title": "改名"}, {"author": ""}, {"lytvpk_manual.author": "true"}} {
		d := openEditFixture(t, a, path)
		selected := selectEditFixture(t, a.vpkEdits.active[d.SessionID].images, "pic.gif", editGIF(t))
		if err := a.SaveVPKEdit(d.SessionID, patch, selected.ID); err == nil {
			t.Fatal("accepted invalid patch")
		}
		if !bytes.Equal(original, readEditFixture(t, GetMetaFilePath(path))) {
			t.Fatal("changed meta")
		}
		if _, err := os.Stat(sidecarPath(path, ".gif")); !os.IsNotExist(err) {
			t.Fatal("wrote GIF")
		}
	}
	d := openEditFixture(t, a, path)
	if err := a.SaveVPKEdit(d.SessionID, map[string]string{"title": "after"}, "unknown"); err == nil {
		t.Fatal("accepted invalid image")
	}
	if !bytes.Equal(original, readEditFixture(t, GetMetaFilePath(path))) {
		t.Fatal("committed partial metadata")
	}
	d = openEditFixture(t, a, path)
	if err := os.WriteFile(GetMetaFilePath(path), []byte(`{"title":"other"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveVPKEdit(d.SessionID, map[string]string{"title": "after"}, ""); !errors.Is(err, errEditStale) {
		t.Fatal(err)
	}
	d = openEditFixture(t, a, path)
	renamed, err := a.RenameVPKFile(path, "moved.vpk")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SaveVPKEdit(d.SessionID, map[string]string{"title": "after"}, ""); !errors.Is(err, errEditStale) {
		t.Fatal(err)
	}
	if err := os.WriteFile(GetMetaFilePath(renamed), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.BeginVPKEdit(renamed); err == nil {
		t.Fatal("accepted corrupt metadata")
	}
}

func TestVPKEditImageOnlyAndShutdown(t *testing.T) {
	a, path := setupEditFixture(t, "photo.vpk", editAddonURL, "", true)
	d := openEditFixture(t, a, path)
	image := selectEditFixture(t, a.vpkEdits.active[d.SessionID].images, "pic.gif", editGIF(t))
	if err := a.SaveVPKEdit(d.SessionID, nil, image.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(GetMetaFilePath(path)); !os.IsNotExist(err) {
		t.Fatal("image-only edit created metadata")
	}
	d = openEditFixture(t, a, path)
	a.vpkEdits.shutdown()
	if err := a.SaveVPKEdit(d.SessionID, nil, ""); !errors.Is(err, errEditExpired) {
		t.Fatal(err)
	}
	if _, err := a.BeginVPKEdit(path); !errors.Is(err, errEditExpired) {
		t.Fatal(err)
	}
}
