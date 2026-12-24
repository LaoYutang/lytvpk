package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/panjf2000/ants/v2"

	"vpk-manager/internal/network"
)

func editImageFixture(n int) string {
	return fmt.Sprintf("https://images.steamusercontent.com/ugc/%d/%040X/", n, n)
}

func TestEditWorkshopGallerySources(t *testing.T) {
	app, op := newAPIRequestTestOperation(t, network.APILinePrimary)
	im := newEditImages(t.Context())
	defer im.close()
	var calls int
	setAPIRequestTestTransport(op, func(r *http.Request) (*http.Response, error) {
		calls++
		id := r.URL.Query().Get("id")
		if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/detail") || r.URL.Query().Get("with_previews") != "1" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
		}
		cover, previews := editImageFixture(1), "[]"
		if id == "100002" || id == "100003" {
			cover = ""
		}
		if id == "100001" || id == "100002" {
			alias := strings.Replace(editImageFixture(2), "images.", "cdn.", 1)
			previews = fmt.Sprintf(`[{"preview_type":0,"preview_url":%q},{"preview_type":0,"preview_url":%q},{"preview_type":0,"preview_url":%q},{"preview_type":1,"preview_url":%q},{"preview_type":3,"preview_url":%q},{"preview_type":-1,"preview_url":%q},{"preview_type":0,"preview_url":"http://127.0.0.1/proxy"},{"preview_type":0,"preview_url":"https://example.invalid/ugc/3/test/"},{"preview_type":0,"preview_url":""}]`,
				editImageFixture(2)+"?imw=320", strings.TrimSuffix(alias, "/"), editImageFixture(1), editImageFixture(3), editImageFixture(4), editImageFixture(5))
		}
		return workshopJSONResponse(r, fmt.Sprintf(`{"response":{"publishedfiledetails":[{"publishedfileid":%q,"title":"Title","creator":"76561198000000000","description":"Body","cover_url":%q,"preview_url":%q,"previews":%s}]}}`, id, cover, editImageFixture(2), previews)), nil
	})
	for _, tc := range []struct {
		id    string
		roles string
	}{
		{"100001", "cover preview"}, {"100002", "preview preview"}, {"100003", ""}, {"100004", "cover"}, {"100001", "cover preview"},
	} {
		item, err := app.queryEditWorkshop(im, tc.id)
		if err != nil || item.WorkshopID != tc.id || item.Title != "Title" || item.Description != "Body" || item.Warning != "" {
			t.Fatalf("detail=%+v, err=%v", item, err)
		}
		payload, err := json.Marshal(item)
		if err != nil || bytes.Contains(payload, []byte(`"author":`)) || bytes.Contains(payload, []byte(`"creator":`)) || bytes.Contains(payload, []byte("76561198000000000")) {
			t.Fatalf("unexpected creator data in editor response: %s, %v", payload, err)
		}
		var roles []string
		for _, entry := range item.Images {
			roles = append(roles, entry.Role)
			if entry.ID == "" || strings.Contains(entry.ID, "://") {
				t.Fatal("exposed image source")
			}
			if entry.Role == "cover" && im.active[entry.ID].url != editImageFixture(1) {
				t.Fatal("expanded preview replaced actual cover")
			}
		}
		if strings.Join(roles, " ") != tc.roles {
			t.Fatalf("%s: %v", tc.id, roles)
		}
	}
	if _, err := app.queryEditWorkshop(im, "file:///picture.jpg"); err == nil {
		t.Fatal("accepted invalid ID")
	}
	if _, err := app.loadEditImage(im, editImageFixture(1), false); err == nil {
		t.Fatal("accepted arbitrary URL")
	}
	if calls != 4 || im.dir != "" {
		t.Fatalf("calls=%d dir=%q", calls, im.dir)
	}
	// Browsing shares the expanded cache but keeps the original browser semantics.
	detail, err := app.FetchWorkshopDetail("100001")
	if err != nil || detail.PreviewUrl != editImageFixture(2) || calls != 4 {
		t.Fatalf("unexpected browser preview=%s calls=%d err=%v", detail.PreviewUrl, calls, err)
	}
	if _, ok := getWorkshopCache(op.cachePrefix() + "detail:raw:100001"); ok {
		t.Fatal("expanded detail populated the basic detail cache")
	}
}

func TestEditWorkshopLegacyCoverFallback(t *testing.T) {
	app, op := newAPIRequestTestOperation(t, network.APILineBackup)
	im := newEditImages(t.Context())
	defer im.close()
	var calls []string
	failCover := true
	setAPIRequestTestTransport(op, func(r *http.Request) (*http.Response, error) {
		id := r.URL.Query().Get("id")
		if r.URL.Query().Get("with_previews") == "1" {
			calls = append(calls, "full")
			return workshopJSONResponse(r, fmt.Sprintf(`{"response":{"publishedfiledetails":[{"publishedfileid":%q,"title":"Expanded","description":"Description","preview_url":%q,"previews":[{"preview_url":%q}]}]}}`, id, editImageFixture(2), editImageFixture(2))), nil
		}
		calls = append(calls, "base")
		if id == "100006" && failCover {
			failCover = false
			return nil, errors.New("legacy cover unavailable")
		}
		return workshopJSONResponse(r, fmt.Sprintf(`{"response":{"publishedfiledetails":[{"publishedfileid":%q,"title":"Basic","preview_url":%q}]}}`, id, editImageFixture(1))), nil
	})
	for _, tc := range []struct {
		id          string
		wantCalls   int
		wantWarning bool
	}{
		{"100005", 2, false}, // Cold legacy response.
		{"100005", 2, false}, // Both cache entries are reusable.
		{"100006", 4, true},  // The basic lookup fails.
		{"100006", 5, false}, // Only the basic lookup needs retrying.
	} {
		item, err := app.queryEditWorkshop(im, tc.id)
		if len(calls) != tc.wantCalls {
			t.Fatalf("%s: unexpected request sequence %v", tc.id, calls)
		}
		if err != nil || item.Title != "Expanded" || item.Description != "Description" {
			t.Fatalf("legacy detail=%+v err=%v", item, err)
		}
		if tc.wantWarning {
			if item.Warning == "" || len(item.Images) != 1 || item.Images[0].Role != "preview" {
				t.Fatalf("substituted screenshot for unavailable cover: %+v", item)
			}
		} else if item.Warning != "" || len(item.Images) != 2 || item.Images[0].Role != "cover" ||
			im.active[item.Images[0].ID].url != editImageFixture(1) || item.Images[1].Role != "preview" {
			t.Fatalf("incorrect legacy cover: %+v", item)
		}
	}
	if got := strings.Join(calls, " "); got != "full base full base base" {
		t.Fatalf("unexpected compatibility requests: %s", got)
	}
}

func TestEditWorkshopOnlyMissingCoverCanRequestBasicDetail(t *testing.T) {
	app, op := newAPIRequestTestOperation(t, network.APILinePrimary)
	im := newEditImages(t.Context())
	defer im.close()
	var calls int
	setAPIRequestTestTransport(op, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Query().Get("with_previews") != "1" {
			t.Fatalf("unexpected basic query: %s", r.URL)
		}
		id := r.URL.Query().Get("id")
		fields := map[string]string{
			"100007": `"cover_url":null`,
			"100008": `"cover_url":123`,
			"100009": `"result":9`,
			"100010": `"file_type":2`,
		}
		return workshopJSONResponse(r, fmt.Sprintf(`{"response":{"publishedfiledetails":[{"publishedfileid":%q,%s,"preview_url":%q,"previews":[{"preview_url":%q}]}]}}`, id, fields[id], editImageFixture(2), editImageFixture(2))), nil
	})
	for _, id := range []string{"100007", "100008"} {
		result, err := app.queryEditWorkshop(im, id)
		if err != nil || len(result.Images) != 1 || result.Images[0].Role != "preview" || (result.Warning != "") != (id == "100008") {
			t.Fatalf("invalid cover replaced by screenshot: %+v err=%v", result, err)
		}
	}
	for _, id := range []string{"100009", "100010"} {
		if result, err := app.queryEditWorkshop(im, id); err == nil || len(result.Images) != 0 {
			t.Fatalf("invalid workshop item accepted: %+v", result)
		}
	}
	if calls != 4 {
		t.Fatalf("expected one call per ID, got %d", calls)
	}
}

type editLoadResult struct {
	info VPKEditImage
	err  error
}

func TestEditWorkshopLateQueryAndRetry(t *testing.T) {
	app, op := newAPIRequestTestOperation(t, network.APILinePrimary)
	im := newEditImages(t.Context())
	defer im.close()
	started := make(chan struct{})
	release := make(chan struct{})
	var extras atomic.Int32
	setAPIRequestTestTransport(op, func(r *http.Request) (*http.Response, error) {
		id := r.URL.Query().Get("id")
		if r.URL.Query().Get("with_previews") != "1" {
			t.Error("requested basic detail after a failed or canceled query")
			return nil, errors.New("unexpected fallback")
		}
		if id == "100011" {
			close(started)
			// Simulate a delayed server that ignores cancellation.
			<-release
		}
		if extras.Add(1) == 1 {
			return nil, errors.New("gallery unavailable")
		}
		return workshopJSONResponse(r, fmt.Sprintf(`{"response":{"publishedfiledetails":[{"publishedfileid":%q,"title":%q,"cover_url":%q,"previews":[{"preview_type":0,"preview_url":%q}]}]}}`, id, id, editImageFixture(7), editImageFixture(8))), nil
	})
	first := make(chan error, 1)
	if err := ants.Submit(func() {
		_, err := app.queryEditWorkshop(im, "100011")
		first <- err
	}); err != nil {
		t.Fatal(err)
	}
	awaitEditResult(t, started)
	result, err := app.queryEditWorkshop(im, "100012")
	close(release)
	if got := awaitEditResult(t, first); !errors.Is(got, context.Canceled) {
		t.Fatalf("late result accepted: %v", got)
	}
	if _, ok := getWorkshopCache(op.cachePrefix() + "detail:raw:previews:100011"); ok {
		t.Fatal("canceled detail query polluted the shared workshop cache")
	}
	if _, ok := getWorkshopCache(op.cachePrefix() + "detail:raw:previews:100012"); ok {
		t.Fatal("failed detail result was cached")
	}
	if err == nil || result.Title != "" || len(result.Images) != 0 || im.currentID != "100012" {
		t.Fatalf("failed query published a result: %+v, %v", result, err)
	}
	next, err := app.queryEditWorkshop(im, "100012")
	if err != nil || next.Title != "100012" || next.Warning != "" || len(next.Images) != 2 || next.Images[0].Role != "cover" {
		t.Fatalf("could not recover expanded gallery: %+v, %v", next, err)
	}
	if _, ok := getWorkshopCache(op.cachePrefix() + "detail:raw:previews:100012"); !ok {
		t.Fatal("recovered detail was not cached")
	}
}

func startEditLoad(t *testing.T, app *App, im *editImages, id string) <-chan editLoadResult {
	t.Helper()
	done := make(chan editLoadResult, 1)
	if err := ants.Submit(func() {
		info, err := app.loadEditImage(im, id, false)
		done <- editLoadResult{info, err}
	}); err != nil {
		t.Fatal(err)
	}
	return done
}

func awaitEditResult[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the independent image request")
		var zero T
		return zero
	}
}

func TestEditWorkshopIndependentLoadsAndDeduplication(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	im := newEditImages(ctx)
	defer im.close()
	defer cancel()
	previews := []WorkshopPreviewImage{{PreviewUrl: editImageFixture(2)}, {PreviewUrl: editImageFixture(3)}}
	images := im.galleryLocked(editImageFixture(1), previews)
	slow, fast, failure := images[0].ID, images[1].ID, images[2].ID
	first := coverIOPNG(t, 8, 8)
	other := editGIF(t)
	var slowCount, fastCount, failCount atomic.Int32
	wait := make(chan struct{})
	started := make(chan struct{}, 2)
	app := &App{coverTransport: workshopRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case editImageFixture(1):
			slowCount.Add(1)
			started <- struct{}{}
			select {
			case <-wait:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		case editImageFixture(2):
			fastCount.Add(1)
		case editImageFixture(3):
			if failCount.Add(1) == 1 {
				return coverIOResponse(bytes.NewReader(first[:12]), int64(len(first))), nil
			}
			return coverIOResponse(bytes.NewReader(other), int64(len(other))), nil
		default:
			return nil, errors.New("unexpected request")
		}
		return coverIOResponse(bytes.NewReader(first), int64(len(first))), nil
	})}
	left := startEditLoad(t, app, im, slow)
	awaitEditResult(t, started)
	same := startEditLoad(t, app, im, slow)
	if _, _, err := im.output(slow); err == nil {
		t.Fatal("pending image accepted for save")
	}
	ready := awaitEditResult(t, startEditLoad(t, app, im, fast))
	if ready.err != nil || ready.info.ID == "" || ready.info.Name != "" {
		t.Fatalf("fast: %+v", ready)
	}
	ext, saved, err := im.output(ready.info.ID)
	if err != nil || ext != ".png" || !bytes.Equal(saved, first) {
		t.Fatalf("save blocked or lost original: %v", err)
	}
	for range 2 {
		if _, err := app.loadEditImage(im, failure, false); err == nil {
			t.Fatal("incomplete transfer accepted")
		}
	}
	if failCount.Load() != 1 {
		t.Fatal("implicit retry of a failed image")
	}
	retry, err := app.loadEditImage(im, failure, true)
	if err != nil || retry.ID == ready.info.ID || failCount.Load() != 2 {
		t.Fatalf("retry failed: %v", err)
	}
	close(wait)
	for _, res := range []editLoadResult{awaitEditResult(t, left), awaitEditResult(t, same)} {
		if res.err != nil || res.info.ID != ready.info.ID {
			t.Fatalf("content not deduplicated: %v", res.err)
		}
	}
	if merged := im.galleryLocked(editImageFixture(1), previews); len(merged) != 2 || merged[0].Role != "cover" || merged[0].ID != slow {
		t.Fatalf("wrong role or order: %+v", merged)
	}
	for range 2 {
		if cached, err := app.loadEditImage(im, slow, true); err != nil || cached.ID != ready.info.ID {
			t.Fatal("cache not reused")
		}
		if ext, b, err := im.output(retry.ID); err != nil || ext != ".gif" || !bytes.Equal(b, other) {
			t.Fatal("GIF bytes not preserved")
		}
	}
	if slowCount.Load() != 1 || fastCount.Load() != 1 || failCount.Load() != 2 {
		t.Fatal("extra original image download")
	}
	if files, err := os.ReadDir(im.dir); err != nil || len(files) != 2 {
		t.Fatalf("unexpected cached files: %v, %v", files, err)
	}
	im.galleryLocked(editImageFixture(100), nil)
	if _, _, err := im.output(ready.info.ID); err == nil {
		t.Fatal("accepted a stale selection from the previous gallery")
	}
	if _, err := app.loadEditImage(im, slow, false); err == nil {
		t.Fatal("accepted a stale download handle")
	}
	im.galleryLocked(editImageFixture(1), previews)
	if restored, err := app.loadEditImage(im, slow, false); err != nil || restored.ID != ready.info.ID || slowCount.Load() != 1 {
		t.Fatal("returning to the original gallery did not reuse its cached file")
	}
	if err := os.WriteFile(im.active[slow].original.path, other, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := im.output(ready.info.ID); err == nil {
		t.Fatal("changed file accepted")
	}
}

func TestEditWorkshopCancellationAndIsolation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	im := newEditImages(ctx)
	var previews []WorkshopPreviewImage
	for n := 2; n <= 21; n++ {
		previews = append(previews, WorkshopPreviewImage{PreviewUrl: editImageFixture(n)})
	}
	gallery := im.galleryLocked(editImageFixture(1), previews)
	started := make(chan struct{}, len(gallery))
	app := &App{coverTransport: workshopRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	var pending []<-chan editLoadResult
	for _, item := range gallery {
		pending = append(pending, startEditLoad(t, app, im, item.ID))
	}
	for range cap(im.slots) {
		awaitEditResult(t, started)
	}
	im.mu.Lock()
	im.galleryLocked(editImageFixture(100), nil)
	im.mu.Unlock()
	for _, done := range pending {
		if result := awaitEditResult(t, done); result.err == nil || result.info.ID != "" {
			t.Fatal("stale image published")
		}
	}
	if len(started) != 0 {
		t.Fatalf("extra network starts after cancellation: %d", len(started))
	}
	cancel()
	im.close()
	if _, err := os.Stat(im.dir); !os.IsNotExist(err) {
		t.Fatalf("temp directory left behind: %v", err)
	}
}

func TestEditWorkshopUsesPreferredIPForOriginal(t *testing.T) {
	// Use the actual image dialer. Only the test port and certificate name
	// change, so the Steam hostname must be routed to the configured address.
	old := network.GlobalIPSelector
	network.GlobalIPSelector = &network.IPSelector{}
	defer func() { network.GlobalIPSelector = old }()
	network.GlobalIPSelector.SetFixedIP("127.0.0.1")
	data := coverIOPNG(t, 18, 8)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "images.steamusercontent.com" || r.URL.RawQuery != "" || r.Header.Get("Accept-Encoding") != "identity" {
			t.Errorf("wrong cover request: %s %s", r.Host, r.URL)
		}
		_, _ = w.Write(data)
	}))
	defer server.Close()
	app := &App{workshopPreferredIP: true}
	client, err := app.newCoverClient(app.GetWorkshopProxyConfig())
	if err != nil {
		t.Fatal(err)
	}
	tr := client.Transport.(*http.Transport)
	tr.Proxy = nil
	tr.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.TLSClientConfig.ServerName = "127.0.0.1"
	dial := tr.DialContext
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	tr.DialContext = func(ctx context.Context, networkName, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		conn, err := dial(ctx, networkName, net.JoinHostPort(host, port))
		if err == nil && conn.RemoteAddr().String() != server.Listener.Addr().String() {
			t.Errorf("wrong destination %v", conn.RemoteAddr())
		}
		return conn, err
	}
	app.coverTransport = tr
	im := newEditImages(t.Context())
	defer im.close()
	item := im.galleryLocked(editImageFixture(1)+"?imw=120", nil)[0]
	result, err := app.loadEditImage(im, item.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	server.Close()
	if _, original, err := im.output(result.ID); err != nil || !bytes.Equal(original, data) {
		t.Fatalf("offline output: %v", err)
	}
}
