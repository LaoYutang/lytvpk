package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRotationMapAndSurvivorIsolation(t *testing.T) {
	a, l := rotationFixture(t, "solo.vpk", "b.vpk", "disabled/a.vpk", "disabled/body.vpk", "disabled/map.vpk", "disabled/shared.vpk", "disabled/voice.vpk", "disabled/platform.vpk")
	l.Classes = map[string]string{"solo.vpk": "survivor", "body.vpk": "survivor", "voice.vpk": "voice", "shared.vpk": "sound", "platform.vpk": "platform"}
	shared := ModPart{File: "shared.vpk", Kind: "shared"}
	l.Packs = []ModPack{
		{ID: "pack-survivor", Name: "幸存者", Type: "survivor", Parts: []ModPart{
			{File: "body.vpk", Kind: "whole"}, shared, {File: "voice.vpk", Kind: "optional", Use: true}, {File: "platform.vpk", Kind: "platform"},
		}},
		{ID: "pack-map", Name: "章节", Type: "map", Parts: []ModPart{
			{File: "map.vpk", Kind: "main"}, shared,
			{File: "a.vpk", Kind: "choice", Group: "结局", Use: true}, {File: "b.vpk", Kind: "choice", Group: "结局"},
		}},
	}
	l = rotationSave(t, a, l)
	run := func(cat, mode, id string) {
		t.Helper()
		if _, err := a.RotateCategory(l.Root, l.Revision, cat, mode, id); err != nil {
			t.Fatal(err)
		}
		var err error
		l, err = a.GetModLibrary()
		if err != nil {
			t.Fatal(err)
		}
	}
	run("survivor", "pack", "")
	assertEnabledNames(t, a, "body.vpk", "b.vpk")
	run("survivor", "switch", "pack-survivor")
	run("pack", "switch", "pack-map")
	assertEnabledNames(t, a, "body.vpk", "voice.vpk", "map.vpk", "a.vpk", "shared.vpk")
	if err := a.ToggleVPKFile(filepath.Join(l.Root, "a.vpk")); err == nil {
		t.Fatal("disabled the only selected choice")
	}
	l.PackTypes[1].Name = "地图合集"
	l.Categories[1].Name = "人物音效"
	l = rotationSave(t, a, l)
	run("survivor", "switch", "")
	assertEnabledNames(t, a, "solo.vpk", "a.vpk", "map.vpk", "shared.vpk")
	run("pack", "switch", "pack-map")
	assertEnabledNames(t, a, "solo.vpk", "b.vpk")
	if l.Classes["voice.vpk"] != "voice" || l.Packs[1].Type != "map" || l.Classes["map.vpk"] != "" {
		t.Fatal("category or type changed")
	}
}

func TestRotationPackChoices(t *testing.T) {
	a, l := rotationFixture(t, "solo.vpk", "disabled/body.vpk", "disabled/a.vpk", "disabled/b.vpk", "disabled/c.vpk", "disabled/d.vpk")
	for _, f := range a.GetVPKFiles() {
		l.Classes[f.Name] = "survivor"
	}
	parts := []ModPart{
		{File: "body.vpk", Kind: "whole"},
		{File: "a.vpk", Kind: "choice", Group: "服装"},
		{File: "b.vpk", Kind: "choice", Group: "服装"},
		{File: "c.vpk", Kind: "random", Group: "发型"},
		{File: "d.vpk", Kind: "random", Group: "发型"},
	}
	l.Packs = []ModPack{{Name: "组合", Type: "survivor", ID: "pack-main", Parts: parts}}
	if _, err := a.SaveModLibrary(l); err == nil {
		t.Fatal("empty fixed choice accepted")
	}
	parts[1].Use, parts[2].Use = true, true
	if _, err := a.SaveModLibrary(l); err == nil {
		t.Fatal("multiple fixed choices accepted")
	}
	parts[1].Use = false
	l = rotationSave(t, a, l)
	for i := 0; i < 6; i++ {
		if _, err := a.RotateCategory(l.Root, l.Revision, "survivor", "switch", "pack-main"); err != nil {
			t.Fatal(err)
		}
		l.Revision++
		chosen := "c.vpk"
		if _, err := os.Stat(filepath.Join(l.Root, chosen)); os.IsNotExist(err) {
			chosen = "d.vpk"
		}
		assertEnabledNames(t, a, "body.vpk", "b.vpk", chosen)
	}
	if _, err := a.RotateCategory(l.Root, l.Revision, "survivor", "switch", ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(l.Root, "disabled", "b.vpk")); err != nil {
		t.Fatal(err)
	}
	if err := a.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RotateCategory(l.Root, l.Revision+1, "survivor", "switch", "pack-main"); err == nil {
		t.Fatal("missing fixed choice accepted")
	}
	assertEnabledNames(t, a, "solo.vpk")
}

func TestRotationOlderPackLibrary(t *testing.T) {
	a, l := rotationFixture(t, "body.vpk")
	data := []byte(`{"classes":{"body.vpk":"survivor"},"packs":[{"id":"pack-a","name":"旧包","parts":[{"kind":"whole","file":"body.vpk"}]}]}`)
	if err := os.WriteFile(a.libraryPath(), data, 0600); err != nil {
		t.Fatal(err)
	}
	l, err := a.GetModLibrary()
	if err != nil || l.Packs[0].Type != "survivor" || len(l.PackTypes) != 2 {
		t.Fatal(l, err)
	}
	l.PackTypes = append(l.PackTypes, ModCategory{ID: "custom-example", Name: "音效包"})
	l.PackTypes[0].Name = "人物"
	l = rotationSave(t, a, l)
	l.PackTypes[2].Name = "人物"
	if _, err := a.SaveModLibrary(l); err == nil {
		t.Fatal("duplicate name accepted")
	}
}
