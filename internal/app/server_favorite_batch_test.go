package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAddFavoriteServersRechecksConflictsAndReservesNames(t *testing.T) {
	app := newConfigTestApp(t)
	original := SavedServer{
		ID: "keep-id", Name: "服务器1", Address: "EXAMPLE.com:27015", Weight: 7,
		PanelURL: "https://panel.example.com", PanelPasswordEncrypted: "keep-secret",
	}
	recent := RecentServer{Name: original.Name, Address: original.Address, LastConnectedAt: 1234}
	if err := writeJSONFile(app.configDir, app.serversPath, ServerStorage{
		Servers: []SavedServer{original}, RecentServers: []RecentServer{recent},
	}); err != nil {
		t.Fatal(err)
	}

	// 模拟粘贴后，单个添加 / JSON 导入及协议收藏先于本批次完成。
	batch := []FavoriteServerInput{
		{Address: "example.COM", Name: "不应替换"},
		{Address: "localhost"},
		{Address: "127.0.0.1:27015"},
		{Address: "example.com:27016"},
		{Address: "EXAMPLE.com:027016", Name: "服务器3"},
		{Address: "2001:db8::1"},
		{Address: "[2001:db8::1]:27015"},
		{Address: "[fe80::1%eth0]:27016", Name: " 服务器2 "},
		{Address: "127.0.0.2", Name: "服务器2"},
		{Address: "sub-domain.example.com", Name: "  多人,一区，电信 "},
		{Address: "localhost:27016"},
	}
	snapshot := app.GetServerStorage()
	snapshot.Servers = append(snapshot.Servers, SavedServer{Name: "服务器4", Address: "LOCALHOST"})
	if err := app.SaveServerStorage(snapshot); err != nil {
		t.Fatal(err)
	}
	if added, err := app.addFavoriteServer("协议收藏", "127.0.0.1"); err != nil || !added {
		t.Fatalf("protocol add: %t, %v", added, err)
	}

	result, err := app.AddFavoriteServers(batch)
	if err != nil {
		t.Fatal(err)
	}
	var saved ServerStorage
	if err := readJSONFile(app.serversPath, &saved); err != nil {
		t.Fatal(err)
	}
	if result.Added != 6 || len(saved.Servers) != 9 || len(result.Storage.Servers) != 9 {
		t.Fatalf("unexpected batch result: %+v", result)
	}
	if saved.Servers[0] != original || !slices.Equal(saved.RecentServers, []RecentServer{recent}) {
		t.Fatalf("existing records changed: %+v", saved)
	}
	if saved.Servers[1].Name != "服务器4" || saved.Servers[2].Name != "协议收藏" {
		t.Fatalf("concurrent changes lost: %+v", saved.Servers[:3])
	}
	public := result.Storage.Servers[0]
	if public.PanelPasswordEncrypted != "" || public.PanelPassword != "" || !public.PanelPasswordSet ||
		!slices.Equal(result.Storage.RecentServers, saved.RecentServers) {
		t.Fatalf("wrong frontend storage: %+v", result.Storage)
	}
	want := []SavedServer{
		{Name: "服务器3", Address: "example.com:27016"},
		{Name: "服务器5", Address: "[2001:db8::1]:27015"},
		{Name: "服务器2", Address: "[fe80::1%eth0]:27016"},
		{Name: "服务器2", Address: "127.0.0.2:27015"},
		{Name: "多人,一区，电信", Address: "sub-domain.example.com:27015"},
		{Name: "服务器6", Address: "localhost:27016"},
	}
	ids := make(map[string]bool)
	for i, server := range saved.Servers {
		if server.ID == "" || ids[server.ID] {
			t.Fatalf("missing or duplicate ID: %v", server)
		}
		ids[server.ID] = true
		if i >= 3 {
			expected := want[i-3]
			expected.ID = server.ID
			if server != expected || result.Storage.Servers[i] != expected {
				t.Fatalf("new server %d: got %+v, want %+v", i, server, expected)
			}
		}
	}
}

func TestAddFavoriteServersRejectsEntireInvalidBatch(t *testing.T) {
	app := newConfigTestApp(t)
	for _, address := range []string{
		"", "garbage", "hello world", "999.2.3.4", "127.00.0.1", "a.b", "a-.example.com",
		"a..com", strings.Repeat("a", 64) + ".com", "example.com:0", "example.com:65536",
		"steam://connect/example.com", "connect 127.0.0.1", "无效.com", "[::1%bad!zone]",
	} {
		_, err := app.AddFavoriteServers([]FavoriteServerInput{
			{Line: 1, Address: "127.0.0.1"}, {Line: 5, Address: address}, {Line: 6, Address: "localhost"},
		})
		if err == nil || !strings.Contains(err.Error(), "第 5 行") {
			t.Errorf("invalid address %q: %v", address, err)
		}
	}
	_, err := app.AddFavoriteServers([]FavoriteServerInput{
		{Address: "localhost"}, {Address: "localhost", Name: "含\x00控制字符"},
	})
	if err == nil || !strings.Contains(err.Error(), "第 2 行") {
		t.Fatalf("invalid duplicate must fail before deduplication: %v", err)
	}
	if _, err := os.Stat(app.serversPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid batch created a file: %v", err)
	}
}

func TestAddFavoriteServersRejectsBrokenStorage(t *testing.T) {
	app := newConfigTestApp(t)
	for _, content := range []string{"{broken", "null", "{}", `{"servers":null}`} {
		if err := os.WriteFile(app.serversPath, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := app.AddFavoriteServers([]FavoriteServerInput{{Address: "localhost"}}); err == nil {
			t.Fatal("broken storage should not be overwritten")
		}
		got, err := os.ReadFile(app.serversPath)
		if err != nil || string(got) != content {
			t.Fatalf("broken file changed: %q, %v", got, err)
		}
	}
}

func TestAppendFavoriteServersSavesOnceAndCanRetry(t *testing.T) {
	app := newConfigTestApp(t)
	if _, err := app.AddFavoriteServers([]FavoriteServerInput{{Address: "localhost:"}}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(app.serversPath)
	if err != nil {
		t.Fatal(err)
	}
	candidates := []SavedServer{
		{Address: "127.0.0.1:27015"}, {Address: "127.0.0.2:27015"}, {Address: "localhost:27015"},
	}
	failure := errors.New("write failed")
	result, err := app.appendFavoriteServers(candidates, func(string, ServerStorage) error { return failure })
	if !errors.Is(err, failure) || result.Added != 0 || len(result.Storage.Servers) != 0 {
		t.Fatalf("failed save should not report progress: %+v, %v", result, err)
	}
	after, err := os.ReadFile(app.serversPath)
	if err != nil || string(after) != string(before) {
		t.Fatalf("failed save changed existing file: %v", err)
	}
	writes := 0
	save := func(path string, storage ServerStorage) error {
		writes++
		return writeFavoriteServerBatch(path, storage)
	}
	result, err = app.appendFavoriteServers(candidates, save)
	if err != nil || writes != 1 || result.Added != 2 || result.Storage.Servers[2].Name != "服务器3" {
		t.Fatalf("retry: %d writes, %+v, %v", writes, result, err)
	}
	result, err = app.appendFavoriteServers(candidates, save)
	if err != nil || writes != 1 || result.Added != 0 || len(result.Storage.Servers) != 3 {
		t.Fatalf("duplicates: %d writes, %+v, %v", writes, result, err)
	}
}

func TestWriteFavoriteServerBatchCleansUpOnReplaceFailure(t *testing.T) {
	app := newConfigTestApp(t)
	if err := os.Mkdir(app.serversPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeFavoriteServerBatch(app.serversPath, ServerStorage{}); err == nil {
		t.Fatal("expected replacing a directory to fail")
	}
	files, err := filepath.Glob(filepath.Join(app.configDir, ".servers-*.tmp"))
	if err != nil || len(files) != 0 {
		t.Fatalf("temporary files leaked: %v, %v", files, err)
	}
}
