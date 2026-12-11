package app

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/panjf2000/ants/v2"
)

type mcpModFixtureItem struct {
	ID            string   `json:"mod_id"`
	Filename      string   `json:"filename"`
	Title         string   `json:"title"`
	PrimaryTag    string   `json:"primary_tag"`
	SecondaryTags []string `json:"secondary_tags"`
	WorkshopID    string   `json:"workshop_id"`
	Location      string   `json:"location"`
	Enabled       bool     `json:"enabled"`
	Status        string   `json:"status"`
	Reason        string   `json:"reason"`
	Details       *struct {
		Author      string `json:"author"`
		Version     string `json:"version"`
		Description string `json:"description"`
	} `json:"details"`
}

type mcpModFixtureResult struct {
	Items    []mcpModFixtureItem `json:"items"`
	Total    int                 `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"page_size"`
	NextPage int                 `json:"next_page"`
}

func newMCPModLibrary(t *testing.T) (*App, http.Handler, string) {
	t.Helper()
	app, handler := newMCPTestServer(t, nil)
	app.mcpSettings.ModReadAccess = true
	app.mcpSettings.ModWriteAccess = true
	setAPIRequestTestTransport(app.captureAPIOperation(), func(request *http.Request) (*http.Response, error) {
		t.Errorf("local MOD tools attempted a network request: %s %s", request.Method, request.URL.Path)
		return nil, fmt.Errorf("unexpected network request in local MOD fixture")
	})
	pool, err := ants.NewPool(2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Release)
	app.goroutinePool = pool
	root := filepath.Join(t.TempDir(), "private-library-fixture")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	if err := app.SetRootDirectory(root); err != nil {
		t.Fatal(err)
	}
	return app, handler, root
}

func writeMCPModWeaponFixture(t *testing.T, path string) {
	t.Helper()
	writeTestVPK(t, path, map[string][]byte{
		"addoninfo.txt": []byte(`"AddonInfo"
{
    "addontitle" "Fixture AK-47"
    "addonauthor" "Fixture author"
    "addonversion" "1.2"
    "addondescription" "Fixture description"
}`),
		"models/weapons/v_rif_ak47.mdl": []byte("test model"),
	})
}

func callMCPModFixture(t *testing.T, handler http.Handler, tool string, args map[string]any) mcpModFixtureResult {
	t.Helper()
	var output mcpModFixtureResult
	raw := downloadMCPFixtureCall(t, handler, tool, args, &output, "")
	for _, secret := range []string{`"path"`, `"file_path"`, "private-library-fixture", "fixture-preview-image"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("%s exposed %q in its response: %s", tool, secret, raw)
		}
	}
	return output
}

func findMCPModFixture(t *testing.T, items []mcpModFixtureItem, filename string) mcpModFixtureItem {
	t.Helper()
	for _, item := range items {
		if item.Filename == filename && item.ID != "" {
			return item
		}
	}
	t.Fatalf("missing %q with usable mod_id: %+v", filename, items)
	return mcpModFixtureItem{}
}

func assertMCPModFile(t *testing.T, path string, wantExists bool) {
	t.Helper()
	_, err := os.Stat(path)
	if (wantExists && err != nil) || (!wantExists && !os.IsNotExist(err)) {
		t.Fatalf("os.Stat(%q) = %v, want existence %t", path, err, wantExists)
	}
}

func TestMCPModListUsesCachedLibrary(t *testing.T) {
	app, handler, root := newMCPModLibrary(t)
	weaponPath := filepath.Join(root, "weapon.vpk")
	writeMCPModWeaponFixture(t, weaponPath)
	writeLocalScanVPK(t, filepath.Join(root, "disabled", "disabled.vpk"), "")
	writeLocalScanVPK(t, filepath.Join(root, "workshop", "123456.vpk"), "")
	writeLocalScanVPK(t, filepath.Join(root, "_hidden.vpk"), "")
	if err := app.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	cached, ok := app.vpkCache.Load(weaponPath)
	if !ok {
		t.Fatal("weapon fixture did not enter the desktop cache")
	}
	cached.(*VPKFileCache).File.PreviewImage = "fixture-preview-image"
	// A valid VPK created after the desktop scan must not appear in MCP reads.
	writeLocalScanVPK(t, filepath.Join(root, "unscanned.vpk"), "")

	var filenames []string
	for page := 1; page <= 3; page++ {
		output := callMCPModFixture(t, handler, "mod_list", map[string]any{"page": page, "page_size": 1})
		if len(output.Items) != 1 || output.Total != 3 || output.Page != page || output.PageSize != 1 ||
			(page < 3 && output.NextPage != page+1) || (page == 3 && output.NextPage != 0) ||
			output.Items[0].ID == "" || output.Items[0].Details != nil {
			t.Fatalf("unexpected summary page: %+v", output)
		}
		filenames = append(filenames, output.Items[0].Filename)
	}
	slices.Sort(filenames)
	if !slices.Equal(filenames, []string{"123456.vpk", "disabled.vpk", "weapon.vpk"}) {
		t.Fatalf("inconsistent pages: %v", filenames)
	}
	all := callMCPModFixture(t, handler, "mod_list", map[string]any{"include_hidden": true})
	if all.Total != 4 {
		t.Fatalf("expected four cached entries with hidden enabled: %+v", all)
	}
	findMCPModFixture(t, all.Items, "_hidden.vpk")

	filtered := callMCPModFixture(t, handler, "mod_list", map[string]any{
		"query": "fixture ak", "primary_tag": "武器", "secondary_tags": []string{"M16", "AK47"},
		"location": "root", "enabled": true,
	})
	if filtered.Total != 1 {
		t.Fatalf("unexpected filter result: %+v", filtered)
	}
	weapon := findMCPModFixture(t, filtered.Items, "weapon.vpk")
	if weapon.PrimaryTag != "武器" || !slices.Contains(weapon.SecondaryTags, "AK47") || !weapon.Enabled || weapon.Details != nil {
		t.Fatalf("unexpected cached weapon data: %+v", weapon)
	}
	workshop := callMCPModFixture(t, handler, "mod_list", map[string]any{"workshop_id": "123456", "location": "workshop"})
	if item := findMCPModFixture(t, workshop.Items, "123456.vpk"); workshop.Total != 1 || item.WorkshopID != "123456" {
		t.Fatalf("unexpected Workshop filter result: %+v", workshop)
	}
	output := callMCPModFixture(t, handler, "mod_list", map[string]any{"mod_id": weapon.ID})
	detail := findMCPModFixture(t, output.Items, weapon.Filename).Details
	if detail == nil || detail.Author != "Fixture author" || detail.Version != "1.2" || detail.Description != "Fixture description" {
		t.Fatalf("unexpected cached details: %+v", detail)
	}

	var tags struct {
		PrimaryTags   []string `json:"primary_tags"`
		SecondaryTags []string `json:"secondary_tags"`
	}
	downloadMCPFixtureCall(t, handler, "mod_list_tags", map[string]any{"primary_tag": "武器"}, &tags, "")
	if !slices.Equal(slices.Sorted(slices.Values(tags.PrimaryTags)), slices.Sorted(slices.Values(app.GetPrimaryTags()))) ||
		!slices.Equal(tags.SecondaryTags, app.GetSecondaryTags("武器")) ||
		!slices.Contains(tags.SecondaryTags, "AK47") {
		t.Fatalf("MCP tags differ from the desktop catalog: %+v", tags)
	}
}

func TestMCPModSetEnabledKeepsTargetState(t *testing.T) {
	app, handler, root := newMCPModLibrary(t)
	path := filepath.Join(root, "toggle.vpk")
	disabledPath := filepath.Join(root, "disabled", "toggle.vpk")
	writeLocalScanVPK(t, path, "")
	if err := app.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	local := findMCPModFixture(t, callMCPModFixture(t, handler, "mod_list", map[string]any{}).Items, "toggle.vpk")
	args := map[string]any{"mod_ids": []string{local.ID}, "enabled": false, "confirmed": false}
	downloadMCPFixtureCall(t, handler, "mod_set_enabled", args, nil, "CONFIRMATION_REQUIRED")
	assertMCPModFile(t, path, true)
	assertMCPModFile(t, disabledPath, false)
	args["confirmed"] = true
	for _, status := range []string{"changed", "unchanged"} {
		result := callMCPModFixture(t, handler, "mod_set_enabled", args)
		item := findMCPModFixture(t, result.Items, "toggle.vpk")
		if len(result.Items) != 1 || item.Status != status || item.Enabled {
			t.Fatalf("unexpected disable result: %+v", result)
		}
		assertMCPModFile(t, path, false)
		assertMCPModFile(t, disabledPath, true)
	}
	args["enabled"] = true
	args["mod_ids"] = []string{local.ID, "unissued-mod-id"}
	result := callMCPModFixture(t, handler, "mod_set_enabled", args)
	if len(result.Items) != 2 || result.Items[0].Status != "changed" || !result.Items[0].Enabled ||
		result.Items[1].Status != "failed" || result.Items[1].Reason != "mod_not_found" {
		t.Fatalf("unexpected mixed batch results: %+v", result)
	}
	assertMCPModFile(t, path, true)
	assertMCPModFile(t, disabledPath, false)
}

func TestMCPModTagsAndRenameKeepIDsUsable(t *testing.T) {
	app, handler, root := newMCPModLibrary(t)
	path := filepath.Join(root, "weapon.vpk")
	writeMCPModWeaponFixture(t, path)
	workshopMeta := WorkshopMeta{WorkshopID: "345678", Title: "Steam fixture title"}
	if err := writeWorkshopMeta(path, workshopMeta); err != nil {
		t.Fatal(err)
	}
	originalData, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	original := findMCPModFixture(t, callMCPModFixture(t, handler, "mod_list", map[string]any{}).Items, "weapon.vpk")
	setTagsArgs := map[string]any{"mod_ids": []string{original.ID}, "primary_tag": "人物", "secondary_tags": []string{"custom"}, "confirmed": false}
	downloadMCPFixtureCall(t, handler, "mod_set_tags", setTagsArgs, nil, "CONFIRMATION_REQUIRED")
	assertMCPModFile(t, path, true)
	setTagsArgs["confirmed"] = true
	setTags := callMCPModFixture(t, handler, "mod_set_tags", setTagsArgs)
	tagged := findMCPModFixture(t, setTags.Items, "[人物+custom]weapon.vpk")
	if tagged.Status != "changed" {
		t.Fatalf("failed to set tags: %+v", setTags)
	}
	assertMCPModFile(t, path, false)
	assertMCPModFile(t, filepath.Join(root, tagged.Filename), true)

	renameArgs := map[string]any{"mod_id": tagged.ID, "filename": "new-weapon.vpk", "confirmed": false}
	downloadMCPFixtureCall(t, handler, "mod_rename", renameArgs, nil, "CONFIRMATION_REQUIRED")
	assertMCPModFile(t, filepath.Join(root, tagged.Filename), true)
	renameArgs["confirmed"] = true
	rename := callMCPModFixture(t, handler, "mod_rename", renameArgs)
	renamed := findMCPModFixture(t, rename.Items, "[人物+custom]new-weapon.vpk")
	if renamed.Status != "changed" {
		t.Fatalf("failed to rename: %+v", rename)
	}
	assertMCPModFile(t, filepath.Join(root, tagged.Filename), false)
	assertMCPModFile(t, filepath.Join(root, renamed.Filename), true)

	clearTags := callMCPModFixture(t, handler, "mod_set_tags", map[string]any{
		"mod_ids": []string{renamed.ID}, "primary_tag": "", "secondary_tags": []string{}, "confirmed": true,
	})
	cleared := findMCPModFixture(t, clearTags.Items, "new-weapon.vpk")
	if cleared.Status != "changed" {
		t.Fatalf("failed to clear tags: %+v", clearTags)
	}
	assertMCPModFile(t, filepath.Join(root, renamed.Filename), false)
	if data, err := os.ReadFile(filepath.Join(root, cleared.Filename)); err != nil || !bytes.Equal(data, originalData) {
		t.Fatalf("original archive content did not survive tags and rename: %v", err)
	}
	if meta, err := LoadWorkshopMeta(filepath.Join(root, cleared.Filename)); err != nil || meta == nil || *meta != workshopMeta {
		t.Fatalf("Workshop metadata did not survive tags and rename: %+v (%v)", meta, err)
	}
	details := callMCPModFixture(t, handler, "mod_list", map[string]any{"mod_id": cleared.ID})
	item := findMCPModFixture(t, details.Items, cleared.Filename)
	if item.Title != original.Title || item.WorkshopID != workshopMeta.WorkshopID ||
		item.PrimaryTag != original.PrimaryTag || !slices.Equal(item.SecondaryTags, original.SecondaryTags) {
		t.Fatalf("automatic tags or archive title changed: before %+v, after %+v", original, item)
	}
}

func TestMCPModWritesStayInActiveLocalLibrary(t *testing.T) {
	app, handler, root := newMCPModLibrary(t)
	localPath := filepath.Join(root, "local.vpk")
	workshopPath := filepath.Join(root, "workshop", "123456.vpk")
	outsidePath := filepath.Join(t.TempDir(), "private-library-fixture-outside", "outside.vpk")
	for _, path := range []string{localPath, workshopPath, outsidePath} {
		writeLocalScanVPK(t, path, "")
	}
	if err := writeWorkshopMeta(localPath, WorkshopMeta{WorkshopID: "345678", Title: "Local metadata fixture"}); err != nil {
		t.Fatal(err)
	}
	if err := app.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	listed := callMCPModFixture(t, handler, "mod_list", map[string]any{})
	local := findMCPModFixture(t, listed.Items, "local.vpk")
	workshop := findMCPModFixture(t, listed.Items, "123456.vpk")

	checkFailure := func(t *testing.T, tool string, args map[string]any, want string) {
		t.Helper()
		args["confirmed"] = true
		result := callMCPModFixture(t, handler, tool, args)
		if len(result.Items) != 1 || result.Items[0].Status != "failed" || result.Items[0].Reason != want {
			t.Fatalf("%s should fail with %s: %+v", tool, want, result)
		}
	}
	checkFailure(t, "mod_set_enabled", map[string]any{"mod_ids": []string{workshop.ID}, "enabled": false}, "workshop_read_only")
	checkFailure(t, "mod_set_tags", map[string]any{
		"mod_ids": []string{workshop.ID}, "primary_tag": "人物", "secondary_tags": []string{},
	}, "workshop_read_only")
	checkFailure(t, "mod_rename", map[string]any{"mod_id": workshop.ID, "filename": "new.vpk"}, "workshop_read_only")
	checkFailure(t, "mod_rename", map[string]any{"mod_id": outsidePath, "filename": "new.vpk"}, "mod_not_found")
	for _, filename := range []string{"../escaped.vpk", "[人物]escaped.vpk"} {
		downloadMCPFixtureCall(t, handler, "mod_rename", map[string]any{
			"mod_id": local.ID, "filename": filename, "confirmed": true,
		}, nil, "INVALID_ARGUMENT")
	}
	assertMCPModFile(t, localPath, true)
	assertMCPModFile(t, filepath.Join(filepath.Dir(root), "escaped.vpk"), false)
	assertMCPModFile(t, filepath.Join(root, "[人物]escaped.vpk"), false)
	assertMCPModFile(t, workshopPath, true)
	assertMCPModFile(t, outsidePath, true)

	const preexisting = "preexisting destination"
	for _, tc := range []struct {
		name   string
		tool   string
		args   map[string]any
		target string
	}{
		{"set enabled", "mod_set_enabled", map[string]any{"mod_ids": []string{local.ID}, "enabled": false}, filepath.Join(root, "disabled", "local.vpk")},
		{"set tags", "mod_set_tags", map[string]any{"mod_ids": []string{local.ID}, "primary_tag": "人物", "secondary_tags": []string{}}, filepath.Join(root, "[人物]local.vpk")},
		{"rename", "mod_rename", map[string]any{"mod_id": local.ID, "filename": "taken.vpk"}, filepath.Join(root, "taken.vpk")},
		{"rename sidecar", "mod_rename", map[string]any{"mod_id": local.ID, "filename": "sidecar-conflict.vpk"}, filepath.Join(root, "sidecar-conflict.meta")},
	} {
		t.Run(tc.name+" collision", func(t *testing.T) {
			// The destination is on disk, but absent from the cache used to issue IDs.
			if err := os.MkdirAll(filepath.Dir(tc.target), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(tc.target, []byte(preexisting), 0644); err != nil {
				t.Fatal(err)
			}
			checkFailure(t, tc.tool, tc.args, "name_conflict")
			assertMCPModFile(t, localPath, true)
			if data, err := os.ReadFile(tc.target); err != nil || string(data) != preexisting {
				t.Fatalf("destination was changed: %q (%v)", data, err)
			}
		})
	}

	const replacement = "replacement file outside the desktop cache"
	if err := os.WriteFile(localPath, []byte(replacement), 0644); err != nil {
		t.Fatal(err)
	}
	checkFailure(t, "mod_rename", map[string]any{"mod_id": local.ID, "filename": "new.vpk"}, "stale_mod")
	assertMCPModFile(t, filepath.Join(root, "new.vpk"), false)
	if data, err := os.ReadFile(localPath); err != nil || string(data) != replacement {
		t.Fatalf("replacement file was changed: %q (%v)", data, err)
	}

	newRoot := t.TempDir()
	newLocalPath := filepath.Join(newRoot, "local.vpk")
	writeLocalScanVPK(t, newLocalPath, "")
	if err := app.SetRootDirectory(newRoot); err != nil {
		t.Fatal(err)
	}
	if err := app.ScanVPKFiles(); err != nil {
		t.Fatal(err)
	}
	checkFailure(t, "mod_rename", map[string]any{"mod_id": local.ID, "filename": "new.vpk"}, "mod_not_found")
	assertMCPModFile(t, newLocalPath, true)
	assertMCPModFile(t, localPath, true)
}
