package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vpk-manager/internal/network"
)

func downloadTestProxy(t *testing.T, handler http.HandlerFunc) network.WorkshopProxyConfig {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return network.WorkshopProxyConfig{
		Enabled: true, Type: "http", Host: "127.0.0.1", Port: server.Listener.Addr().(*net.TCPAddr).Port,
	}
}

func newDownloadProxyApp(t *testing.T, config network.WorkshopProxyConfig) *App {
	t.Helper()
	isolatePersistentDownloadTasks(t)
	app := newPersistentDownloadTestApp(t.TempDir(), t.TempDir())
	app.workshopProxyConfig = config
	app.maxConcurrentDownloads = 1
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := app.pauseDownloadsForExit(ctx); err != nil {
			t.Error(err)
		}
	})
	return app
}

func TestDownloadProxyReservationAndChunks(t *testing.T) {
	payload := bytes.Repeat([]byte("abc"), 2*1024*1024)
	var heads, probes, chunks, next atomic.Int32
	first := downloadTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		if !r.URL.IsAbs() || r.Host != "cdn.invalid" || r.URL.Path != "/first" {
			t.Errorf("unexpected proxy request %s", r.URL)
		}
		switch {
		case r.Method == http.MethodHead:
			heads.Add(1)
		case r.Header.Get("Range") == "bytes=0-0":
			probes.Add(1)
		case r.Header.Get("If-Range") == `"first"` && r.Header.Get("Range") != "":
			chunks.Add(1)
		default:
			t.Errorf("unexpected %s headers %v", r.Method, r.Header)
		}
		w.Header().Set("ETag", `"first"`)
		http.ServeContent(w, r, "test.vpk", time.Time{}, bytes.NewReader(payload))
	})
	second := downloadTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/second" || r.Method != http.MethodGet {
			t.Errorf("unexpected request on new route %s %s", r.Method, r.URL)
		}
		next.Add(1)
		_, _ = io.WriteString(w, "ok")
	})
	app := newDownloadProxyApp(t, first)
	// Dispatch synchronously after changing the config to exercise the gap
	// between reservation and a worker actually being scheduled.
	task := newDownloadTask(WorkshopFileDetails{
		PublishedFileId: "12345", Filename: "test.vpk", FileUrl: "http://cdn.invalid/first",
	}, app.rootDir, true)
	if _, created, err := app.admitMCPWorkshopDownload(t.Context(), task); err != nil || !created {
		t.Fatalf("admit: %v", err)
	}
	var start func()
	app.dispatchDownloads(func(f func()) error { start = f; return nil })
	if start == nil {
		t.Fatal("expected reserved task")
	}
	queued := app.StartDownloadTask(WorkshopFileDetails{
		PublishedFileId: "67890", Filename: "test.vpk", FileUrl: "http://cdn.invalid/second", FileSize: "2",
	}, false)
	assertDownloadWaiting(t, queued)
	app.mu.Lock()
	app.workshopProxyConfig = second
	app.mu.Unlock()
	start()
	assertPauseTestCompletedFile(t, app, task.ID, payload)
	assertPauseTestCompletedFile(t, app, queued, []byte("ok"))
	if heads.Load() != 1 || probes.Load() != 1 || chunks.Load() != 2 || next.Load() != 1 {
		t.Fatalf("head=%d probes=%d chunks=%d queued=%d", heads.Load(), probes.Load(), chunks.Load(), next.Load())
	}
}

func TestDownloadProxyResumeAndRetry(t *testing.T) {
	payload := pauseTestPayload()
	server := newPauseTestServer(t, payload, "range")
	target, err := url.Parse(server.url)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(target.Port())
	if err != nil {
		t.Fatal(err)
	}
	app := newDownloadProxyApp(t, network.WorkshopProxyConfig{Enabled: true, Type: "http", Host: target.Hostname(), Port: port})
	server.url = "http://cdn.invalid/mod.vpk"
	id := startAndPauseTestTask(t, app, server, payload)
	broken := downloadTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusProxyAuthRequired)
	})
	app.mu.Lock()
	app.workshopProxyConfig = broken
	app.mu.Unlock()
	if err := app.ResumeDownloadTask(id); err != nil {
		t.Fatal(err)
	}
	paused := waitPauseTestTask(t, id, func(d DownloadTask) bool { return d.Status == "paused" || d.Status == "failed" })
	if paused.Status != "paused" || paused.DownloadedSize != 16*1024 || !strings.Contains(paused.Notice, "代理") {
		t.Fatalf("lost checkpoint: %s size=%d notice=%q", paused.Status, paused.DownloadedSize, paused.Notice)
	}
	proxy := downloadTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/retry" {
			_, _ = w.Write(payload)
			return
		}
		const offset = 16 * 1024
		if r.Header.Get("Range") != "bytes=16384-" || r.Header.Get("If-Range") != `"pause-test-v1"` {
			t.Errorf("missing resume headers %v", r.Header)
		}
		w.Header().Set("ETag", `"pause-test-v1"`)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, len(payload)-1, len(payload)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[offset:])
	})
	app.mu.Lock()
	app.workshopProxyConfig = proxy
	app.mu.Unlock()
	if err := app.ResumeDownloadTask(id); err != nil {
		t.Fatal(err)
	}
	assertPauseTestCompletedFile(t, app, id, payload)
	if server.getCount.Load() != 1 {
		t.Fatal("resume reused the previous proxy")
	}

	app.mu.Lock()
	app.workshopProxyConfig.Port = 0
	app.mu.Unlock()
	retryID := app.StartDownloadTask(WorkshopFileDetails{
		PublishedFileId: "12346", Filename: "test.vpk", FileUrl: "http://cdn.invalid/retry?token=hidden", FileSize: strconv.Itoa(len(payload)),
	}, false)
	failed := waitPauseTestTask(t, retryID, func(task DownloadTask) bool { return task.Status == "failed" })
	if !strings.Contains(failed.Error, "代理") || strings.Contains(failed.Error, "hidden") {
		t.Fatalf("error = %q", failed.Error)
	}
	app.mu.Lock()
	app.workshopProxyConfig = proxy
	app.mu.Unlock()
	if err := app.RetryDownloadTask(retryID); err != nil {
		t.Fatal(err)
	}
	assertPauseTestCompletedFile(t, app, retryID, payload)
}

func TestDownloadProxyRangeFallbackRejectsLocalRedirect(t *testing.T) {
	var direct, viaProxy atomic.Int32
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		direct.Add(1)
	}))
	defer local.Close()
	proxy := downloadTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		viaProxy.Add(1)
		if r.Header.Get("Range") == "bytes=0-0" {
			// Ignoring Range sends the caller down the single-stream path.
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, local.URL+"/file?token=hidden", http.StatusFound)
	})
	app := newDownloadProxyApp(t, proxy)
	id := app.StartDownloadTask(WorkshopFileDetails{
		PublishedFileId: "direct-15", Filename: "test.vpk", FileUrl: "http://cdn.invalid/signed?token=hidden", FileSize: "6291456",
	}, false)
	failed := waitPauseTestTask(t, id, func(d DownloadTask) bool { return d.Status == "failed" || d.Status == "completed" })
	if failed.Status != "failed" || direct.Load() != 0 || viaProxy.Load() != 2 || strings.Contains(failed.Error, "hidden") || !strings.Contains(failed.Error, "代理") {
		t.Fatalf("status=%s direct=%d proxy=%d error=%q", failed.Status, direct.Load(), viaProxy.Load(), failed.Error)
	}
}

func TestDownloadProxyMCPConnectAndRedaction(t *testing.T) {
	var calls atomic.Int32
	proxy := downloadTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodConnect || r.Host != "cdn.steamusercontent.com:443" {
			t.Errorf("unexpected tunnel target %s %s", r.Method, r.Host)
		}
		w.WriteHeader(http.StatusProxyAuthRequired)
	})
	app := newDownloadProxyApp(t, proxy)
	task := newDownloadTask(WorkshopFileDetails{
		PublishedFileId: "23456", Filename: "test.vpk", FileUrl: "https://cdn.steamusercontent.com/ugc/test?token=hidden",
	}, app.rootDir, false)
	task.policy = mcpWorkshopNoReplace
	if _, created, err := app.admitMCPWorkshopDownload(t.Context(), task); err != nil || !created {
		t.Fatalf("admit: %v", err)
	}
	app.scheduleDownloads()
	failed := waitPauseTestTask(t, task.ID, func(d DownloadTask) bool { return d.Status == "failed" })
	if calls.Load() != 1 || !strings.Contains(failed.Error, "代理") || strings.Contains(failed.Error, "hidden") || !strings.Contains(workshopMCPDownloadFailure(&failed), "代理") {
		t.Fatalf("calls=%d error=%q MCP=%q", calls.Load(), failed.Error, workshopMCPDownloadFailure(&failed))
	}
	client, err := newWorkshopTransferClient(proxy, "", task.FileUrl, true)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	req, _ := http.NewRequest(http.MethodGet, "https://other.invalid/file", nil)
	if err := client.CheckRedirect(req, nil); !errors.Is(err, errMCPWorkshopDownloadURL) {
		t.Fatalf("redirect: %v", err)
	}
}

func TestDownloadProxyInterruptedResponse(t *testing.T) {
	const target = "http://cdn.invalid/file?token=hidden"
	const etag = `"version-one"`
	t.Run("single", func(t *testing.T) {
		payload := pauseTestPayload()
		proxy := downloadTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", etag)
			if r.Header.Get("Range") == "" {
				w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
				_, _ = w.Write(payload[:64])
				return
			}
			if r.Header.Get("Range") != "bytes=64-" || r.Header.Get("If-Range") != etag {
				t.Errorf("unexpected resume request: %v", r.Header)
			}
			http.ServeContent(w, r, "test.vpk", time.Time{}, bytes.NewReader(payload))
		})
		app := newDownloadProxyApp(t, proxy)
		id := app.StartDownloadTask(WorkshopFileDetails{
			PublishedFileId: "12345", Filename: "test.vpk", FileUrl: target, FileSize: strconv.Itoa(len(payload)),
		}, false)
		task := waitPauseTestTask(t, id, func(d DownloadTask) bool { return d.Status == "paused" || d.Status == "failed" })
		if task.Status != "paused" || task.DownloadedSize != 64 || !strings.Contains(task.Notice, "代理") || strings.Contains(task.Notice, "hidden") {
			t.Fatalf("interrupted transfer: %s %d %q", task.Status, task.DownloadedSize, task.Notice)
		}
		if err := app.ResumeDownloadTask(id); err != nil {
			t.Fatal(err)
		}
		assertPauseTestCompletedFile(t, app, id, payload)
	})
	t.Run("chunks", func(t *testing.T) {
		const block = 5 * 1024 * 1024
		payload := make([]byte, block+256)
		proxy := downloadTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", etag)
			if r.Header.Get("Range") == fmt.Sprintf("bytes=%d-%d", block, len(payload)-1) {
				w.Header().Set("Content-Length", "256")
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", block, len(payload)-1, len(payload)))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(payload[:64])
				return
			}
			http.ServeContent(w, r, "test.vpk", time.Time{}, bytes.NewReader(payload))
		})
		app := newDownloadProxyApp(t, proxy)
		client, err := newWorkshopTransferClient(proxy, "", target, false)
		if err != nil {
			t.Fatal(err)
		}
		defer client.CloseIdleConnections()
		task := &DownloadTask{ID: "interrupted", Status: "downloading"}
		// One worker guarantees the first block is complete before the second fails.
		_, err = app.processChunkedDownload(t.Context(), task, target, client, int64(len(payload)), 1, t.TempDir())
		if !errors.Is(err, errDownloadProxy) || task.DownloadedSize != block || task.transfer == nil ||
			len(task.transfer.completedBlocks) != 2 || !task.transfer.completedBlocks[0] || task.transfer.completedBlocks[1] {
			t.Fatalf("chunk checkpoint: %d %#v err=%v", task.DownloadedSize, task.transfer, err)
		}
	})
}

func TestDownloadProxyOptionalHeadRefused(t *testing.T) {
	// Real CDN edges sometimes return 404 on HEAD while still serving GET.
	var heads, gets atomic.Int32
	payload := pauseTestPayload()
	proxy := downloadTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
			heads.Add(1)
			http.NotFound(w, r)
		case http.MethodGet:
			gets.Add(1)
			_, _ = w.Write(payload)
		default:
			t.Errorf("unexpected method: %s", r.Method)
		}
	})
	app := newDownloadProxyApp(t, proxy)
	id := app.StartDownloadTask(WorkshopFileDetails{
		PublishedFileId: "12345", Filename: "test.vpk", FileUrl: "http://cdn.invalid/file",
	}, false)
	assertPauseTestCompletedFile(t, app, id, payload)
	if heads.Load() != 1 || gets.Load() != 1 {
		t.Fatalf("expected both requests on the same proxy: HEAD %d GET %d", heads.Load(), gets.Load())
	}
}

func TestDownloadProxyUnknownLengthAndCancellation(t *testing.T) {
	const target = "http://cdn.invalid/file?token=hidden"
	client := workshopTransferClient{proxied: true, Client: &http.Client{Transport: workshopRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if err := req.Context().Err(); err != nil {
			return nil, err
		}
		return &http.Response{Request: req, StatusCode: http.StatusOK, ContentLength: -1, Body: http.NoBody, Header: make(http.Header)}, nil
	})}}
	if size, err := client.getFileSize(t.Context(), target); err != nil || size != 0 {
		t.Fatalf("unknown HEAD size=%d err=%v", size, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.getFileSize(ctx, target); !errors.Is(err, context.Canceled) || errors.Is(err, errDownloadProxy) {
		t.Fatalf("cancelled HEAD: %v", err)
	}
	client.Transport = workshopRoundTripFunc(func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded })
	if _, err := client.getFileSize(t.Context(), target); !errors.Is(err, errDownloadProxy) || !strings.Contains(err.Error(), "超时") || strings.Contains(err.Error(), "hidden") {
		t.Fatalf("proxy HEAD timeout: %v", err)
	}
}

func TestDownloadProxyPreviewUsesTaskTransport(t *testing.T) {
	var body bytes.Buffer
	if err := png.Encode(&body, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	const source = "https://images.steamusercontent.com/ugc/123/abc/"
	var calls int
	client := workshopTransferClient{proxied: true, Client: &http.Client{Transport: workshopRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != source {
			t.Fatalf("unexpected preview: %s", req.URL)
		}
		resp := &http.Response{Request: req, StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body.Bytes())), Header: make(http.Header)}
		if calls == 2 {
			resp.StatusCode = http.StatusFound
			resp.Header.Set("Location", "https://other.invalid/image")
		}
		return resp, nil
	})}}
	root := t.TempDir()
	path, err := client.fetchCover(t.Context(), source, root, nil)
	if err != nil || filepath.Ext(path) != ".png" {
		t.Fatalf("downloaded preview: %q err=%v", path, err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, body.Bytes()) {
		t.Fatalf("preview: %v bytes=%d", err, len(got))
	}
	if _, err := client.fetchCover(t.Context(), source, root, nil); err == nil {
		t.Fatal("followed redirect")
	}
	if _, err := client.fetchCover(t.Context(), "https://other.invalid/image", root, nil); err == nil {
		t.Fatal("accepted untrusted source")
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 || calls != 2 {
		t.Fatalf("entries=%v calls=%d err=%v", entries, calls, err)
	}
}

func TestCoverPreferredIPPreservesHTTPSRequest(t *testing.T) {
	const host = "images.steamusercontent.com"
	data := coverIOPNG(t, 64, 48)
	var calls atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.Host != host || r.TLS.ServerName != host || "https://"+r.Host+r.RequestURI != coverIOSource {
			t.Errorf("unexpected request: %s %s %s %s", r.Method, r.Host, r.TLS.ServerName, r.RequestURI)
		}
		_, _ = w.Write(data)
	}))
	// Trust a temporary certificate for the source hostname, never the IP.
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{host}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, public, key)
	if err != nil {
		t.Fatal(err)
	}
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	server.StartTLS()
	defer server.Close()
	previous := network.GlobalIPSelector
	network.GlobalIPSelector = &network.IPSelector{}
	t.Cleanup(func() { network.GlobalIPSelector = previous })
	network.GlobalIPSelector.SetFixedIP("127.0.0.1")
	app := &App{workshopPreferredIP: true}
	client, err := app.newCoverClient(network.WorkshopProxyConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	tr := client.Transport.(*http.Transport)
	tr.Proxy = nil // ignore the test host's environment
	tr.TLSClientConfig = &tls.Config{RootCAs: x509.NewCertPool()}
	tr.TLSClientConfig.RootCAs.AddCert(server.Certificate())
	// Substitute only the ephemeral test port. Production chooses the host.
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != host+":443" {
			return nil, fmt.Errorf("unexpected address %s", address)
		}
		return dial(ctx, network, net.JoinHostPort(host, strconv.Itoa(server.Listener.Addr().(*net.TCPAddr).Port)))
	}
	path, err := client.fetchCover(t.Context(), coverIOSource, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) || calls.Load() != 1 {
		t.Fatalf("saved image mismatch, calls=%d err=%v", calls.Load(), err)
	}
}

func TestCoverProxyTakesPriorityAtTaskEntry(t *testing.T) {
	previous := network.GlobalIPSelector
	network.GlobalIPSelector = &network.IPSelector{}
	t.Cleanup(func() { network.GlobalIPSelector = previous })
	network.GlobalIPSelector.SetFixedIP("127.0.0.1")
	var connects, vpks atomic.Int32
	proxy := downloadTestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodConnect && r.Host == "images.steamusercontent.com:443":
			connects.Add(1)
			w.WriteHeader(http.StatusProxyAuthRequired)
		case r.Method == http.MethodGet && r.URL.Path == "/mod.vpk":
			vpks.Add(1)
			_, _ = io.WriteString(w, "ok")
		default:
			t.Errorf("unexpected proxy request %s %s", r.Method, r.Host)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	app := newDownloadProxyApp(t, proxy)
	app.workshopPreferredIP = true
	id := app.StartDownloadTask(WorkshopFileDetails{PublishedFileId: "987654321", Filename: "mod.vpk", FileSize: "2", FileUrl: "http://cdn.invalid/mod.vpk", PreviewUrl: coverIOSource}, true)
	failed := waitCoverStatus(t, id, "failed", "completed")
	if connects.Load() != 1 || vpks.Load() != 1 || !strings.Contains(failed.CoverError, "代理") {
		t.Fatalf("CONNECT=%d VPK=%d cover=%q", connects.Load(), vpks.Load(), failed.CoverError)
	}
}
