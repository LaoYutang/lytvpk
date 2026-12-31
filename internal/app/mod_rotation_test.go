package app

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func rotationFixture(t *testing.T, paths ...string) (*App, ModLibrary) {
	t.Helper()
	a := &App{rootDir: t.TempDir(), configDir: t.TempDir()}
	for _, p := range paths {
		writeLocalScanVPK(t, filepath.Join(a.rootDir, p), "")
	}
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	l, err := a.GetModLibrary()
	if err != nil {
		t.Fatal(err)
	}
	return a, l
}

func rotationSave(t *testing.T, a *App, l ModLibrary) ModLibrary {
	t.Helper()
	saved, err := a.SaveModLibrary(l)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func assertEnabledNames(t *testing.T, a *App, want ...string) {
	t.Helper()
	var actual []string
	for _, f := range a.GetVPKFiles() {
		if _, err := os.Stat(f.Path); err != nil {
			t.Fatal(err)
		}
		if f.Enabled && f.Location != "workshop" {
			actual = append(actual, f.Name)
		}
	}
	slices.Sort(actual)
	slices.Sort(want)
	if !slices.Equal(actual, want) {
		t.Fatalf("enabled %q, want %q", actual, want)
	}
}

func TestRotationIsolationAndOriginalWeapon(t *testing.T) {
	const model = "[人物+Nick+自定义]a.vpk"
	const other = "[人物+Nick]b.vpk"
	const voice = "[人物+Nick]voice.vpk"
	const base = "[人物+Nick+hunter]platform.vpk"
	const gun = "[武器+AK47]old.vpk"
	const alt = "[武器+AK47]new.vpk"
	a, l := rotationFixture(t, model, "disabled/"+other, voice, base, gun, "disabled/"+alt, "workshop/[人物+Nick]readonly.vpk", "disabled/[人物+Ellis]off.vpk")
	l.Classes = map[string]string{model: "survivor", other: "survivor", voice: "voice", base: "platform", "[人物+Ellis]off.vpk": "survivor"}
	l.Auto = []string{"survivor"}
	l = rotationSave(t, a, l)
	if err := a.RotateMods(); err != nil {
		t.Fatal(err)
	}
	assertEnabledNames(t, a, other, voice, base, gun)
	if err := a.ManualRotateMods(RotationConfig{EnableWeapons: true, EnableCharacters: true}); err != nil {
		t.Fatal(err)
	}
	assertEnabledNames(t, a, other, voice, base, alt)
	if _, err := a.RotateCategory(l.Root, l.Revision, "survivor", "solo", ""); err != nil {
		t.Fatal(err)
	}
	assertEnabledNames(t, a, model, voice, base, alt)
}

func TestRotationCrossAndRestore(t *testing.T) {
	paths := []string{"solo.vpk", "disabled/base.vpk", "disabled/required.vpk", "disabled/extra.vpk", "disabled/shared.vpk", "disabled/whole.vpk"}
	for i, r := range survivorRoles {
		paths = append(paths, fmt.Sprintf("disabled/[人物+%s]%d.vpk", r, i))
	}
	a, l := rotationFixture(t, paths...)
	l.Classes = map[string]string{"solo.vpk": "survivor", "base.vpk": "platform", "required.vpk": "survivor", "extra.vpk": "survivor", "shared.vpk": "survivor", "whole.vpk": "survivor"}
	l.Packs = []ModPack{{"pack-all", "整合包", []ModPart{{"whole.vpk", "whole", false, ""}}, "survivor"}}
	for i, r := range survivorRoles {
		name := fmt.Sprintf("[人物+%s]%d.vpk", r, i)
		l.Classes[name] = "survivor"
		parts := []ModPart{{name, "model", false, ""}, {"shared.vpk", "shared", false, ""}}
		if i == 0 {
			parts = append(parts, ModPart{"base.vpk", "platform", false, ""}, ModPart{"required.vpk", "required", false, ""}, ModPart{"extra.vpk", "optional", false, ""})
		}
		l.Packs = append(l.Packs, ModPack{fmt.Sprintf("pack-%d", i), r, parts, "survivor"})
	}
	last := l.Packs[8]
	l.Packs = l.Packs[:8]
	l = rotationSave(t, a, l)
	notes, err := a.RotateCategory(l.Root, l.Revision, "survivor", "cross", "")
	if err != nil || len(notes) != 1 || !strings.Contains(notes[0], "7/8") {
		t.Fatalf("partial matching: %v %v", notes, err)
	}
	assertEnabledNames(t, a, "solo.vpk")
	l.Packs = append(l.Packs, last)
	l = rotationSave(t, a, l)
	if _, err := a.RotateCategory(l.Root, l.Revision, "survivor", "cross", ""); err != nil {
		t.Fatal(err)
	}
	var bodies []string
	for _, p := range paths[6:] {
		bodies = append(bodies, filepath.Base(p))
	}
	assertEnabledNames(t, a, append(bodies, "shared.vpk", "required.vpk")...)
	restarted := &App{rootDir: a.rootDir, configDir: a.configDir}
	if err := restarted.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	l, err = restarted.GetModLibrary()
	if err != nil || len(l.Picks) != 8 {
		t.Fatalf("picks: %v %v", l.Picks, err)
	}
	if _, err := restarted.RotateCategory(l.Root, l.Revision, "survivor", "switch", "pack-all"); err != nil {
		t.Fatal(err)
	}
	assertEnabledNames(t, restarted, "whole.vpk")
	if _, err := restarted.RotateCategory(l.Root, l.Revision+1, "survivor", "switch", ""); err != nil {
		t.Fatal(err)
	}
	assertEnabledNames(t, restarted, "solo.vpk")
}

func TestRotationMissingSoloAndWorkshopNames(t *testing.T) {
	a, l := rotationFixture(t, "a.vpk", "b.vpk", "disabled/pack.vpk", "other.vpk", "disabled/other.vpk", "workshop/a.vpk")
	l.Classes = map[string]string{"a.vpk": "survivor", "b.vpk": "survivor", "pack.vpk": "survivor", "other.vpk": "voice"}
	l.Packs = []ModPack{{"pack-1", "整合包", []ModPart{{"pack.vpk", "whole", false, ""}}, "survivor"}}
	l = rotationSave(t, a, l)
	if err := a.moveLibraryEntryLocked(filepath.Join(l.Root, "workshop", "a.vpk"), filepath.Join(l.Root, "workshop", "renamed.vpk"), os.Rename); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RotateCategory(l.Root, l.Revision, "survivor", "switch", "pack-1"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(l.Root, "disabled", "a.vpk")); err != nil {
		t.Fatal(err)
	}
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	notes, err := a.RotateCategory(l.Root, l.Revision+1, "survivor", "switch", "")
	if err != nil || len(notes) != 2 || !strings.Contains(notes[0], "a.vpk") {
		t.Fatal(notes, err)
	}
	assertEnabledNames(t, a, "b.vpk", "other.vpk")
}

func TestRotationRematchesConstrainedRoles(t *testing.T) {
	pool := map[string][]crossPick{}
	for i, r := range survivorRoles {
		for j := 0; j < 8-i; j++ {
			pool[r] = append(pool[r], crossPick{role: r, pack: fmt.Sprint(j)})
		}
	}
	if got := len(matchSurvivors(pool, nil)); got != 8 {
		t.Fatalf("matched %d", got)
	}
}

func TestRotationClassFollowsTagAndRename(t *testing.T) {
	a, l := rotationFixture(t, "a.vpk", "disabled/b.vpk")
	l.Categories = append(l.Categories, ModCategory{"custom-hud", "界面"})
	l.Classes = map[string]string{"a.vpk": "custom-hud", "b.vpk": "custom-hud"}
	l = rotationSave(t, a, l)
	if err := a.SetVPKTags(filepath.Join(l.Root, "a.vpk"), "其他", []string{"保留"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveModLibrary(l); err == nil {
		t.Fatal("stale revision accepted")
	}
	path, err := a.RenameVPKFile(filepath.Join(l.Root, "[其他+保留]a.vpk"), "renamed.vpk")
	if err != nil {
		t.Fatal(err)
	}
	l, err = a.GetModLibrary()
	if err != nil || l.Classes[filepath.Base(path)] != "custom-hud" {
		t.Fatal(l, err)
	}
	if _, err := a.RotateCategory(l.Root, l.Revision, "custom-hud", "solo", ""); err != nil {
		t.Fatal(err)
	}
	assertEnabledNames(t, a, "b.vpk")
	l.Classes = map[string]string{"[其他+保留]renamed.vpk": "none", "b.vpk": "none"}
	l.Categories = l.Categories[:5]
	rotationSave(t, a, l)
	assertEnabledNames(t, a, "b.vpk")
	if err := a.SetRootDirectory(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	other, err := a.GetModLibrary()
	if err != nil || len(other.Classes) != 0 {
		t.Fatal("directory isolation", err)
	}
}

func TestRotationSidecarCollisionAndRollback(t *testing.T) {
	a, l := rotationFixture(t, "a.vpk", "disabled/b.vpk")
	l.Classes = map[string]string{"a.vpk": "platform", "b.vpk": "platform"}
	l = rotationSave(t, a, l)
	for _, img := range []string{"a.png", "disabled/b.png", "b.png"} {
		if err := os.WriteFile(filepath.Join(l.Root, img), []byte(img), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.RotateCategory(l.Root, l.Revision, "platform", "solo", ""); err == nil {
		t.Fatal("did not catch sidecar collision")
	}
	assertEnabledNames(t, a, "a.vpk")
	if err := os.Remove(filepath.Join(l.Root, "b.png")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RotateCategory(l.Root, l.Revision, "platform", "solo", ""); err != nil {
		t.Fatal(err)
	}
	for src, dst := range map[string]string{"a.png": "disabled/a.png", "disabled/b.png": "b.png"} {
		data, err := os.ReadFile(filepath.Join(l.Root, dst))
		if err != nil || string(data) != src {
			t.Fatal("sidecar", dst, err)
		}
	}
	for _, fail := range []string{"b", "save"} {
		files := map[string]bool{"a": true, "b": true}
		err := commitRotation([]rotationMove{{"a", "c"}, {"b", "d"}}, func(from, to string) error {
			if from == fail {
				return errors.New("locked")
			}
			delete(files, from)
			files[to] = true
			return nil
		}, func() error { return errors.New("save failed") })
		if err == nil || !maps.Equal(files, map[string]bool{"a": true, "b": true}) {
			t.Fatalf("rollback: %v %v", files, err)
		}
	}
}
