package network

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkshopImageSessionAndResponse(t *testing.T) {
	s := NewImageProxyServer(nil)
	if s.WorkshopImageBaseURL() != "" || s.GetProxyUrl(nativeThumbnailFixtureURL) != "" || s.IsLocalPort(0) {
		t.Fatal("unavailable listener exposed a remote URL or port")
	}
	s.port = 1234
	base := s.WorkshopImageBaseURL()
	if !s.IsLocalPort(1234) || s.IsLocalPort(1235) || !strings.HasPrefix(base, "http://127.0.0.1:1234/proxy?token=") || !strings.HasSuffix(base, "&url=") {
		t.Fatal("unexpected local image endpoint")
	}
	const source = nativeThumbnailFixtureURL + "?imw=512&imh=512"
	local := s.GetProxyUrl(source)
	if local != base+url.QueryEscape(source) {
		t.Fatal("preview query was not preserved")
	}
	data := nativeThumbnailGIF(t)
	calls, status := 0, http.StatusOK
	s.thumbnails.client.Transport = nativeThumbnailRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != source || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected target or forwarded credentials")
		}
		return &http.Response{
			StatusCode: status, Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data)),
			Header: http.Header{"Set-Cookie": {"secret"}, "Location": {"https://example.invalid/"}},
		}, nil
	})
	check := func(method, target string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, target, nil)
		r.Header.Set("Cookie", "secret")
		r.Header.Set("Authorization", "secret")
		s.handleProxy(w, r)
		if w.Code != want || w.Header().Get("Location") != "" || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("unexpected image response %d %v", w.Code, w.Header())
		}
		return w
	}
	check(http.MethodGet, strings.Replace(local, s.thumbnails.token, "bad", 1), http.StatusNotFound)
	check(http.MethodGet, strings.Replace(local, "127.0.0.1", "localhost", 1), http.StatusNotFound)
	check(http.MethodPost, local, http.StatusMethodNotAllowed)
	check(http.MethodGet, local+"&url=duplicate", http.StatusBadRequest)
	for _, raw := range []string{
		"http://images.steamusercontent.com/preview.jpg",
		"https://images.steamusercontent.com.example.invalid/preview.jpg",
		"https://user:pass@images.steamusercontent.com/preview.jpg",
		"https://images.steamusercontent.com:8080/preview.jpg",
		"https://127.0.0.1/preview.jpg",
		local,
	} {
		if s.GetProxyUrl(raw) != "" {
			t.Fatal("accepted an unsafe input URL")
		}
		check(http.MethodGet, base+url.QueryEscape(raw), http.StatusBadRequest)
	}
	if calls != 0 {
		t.Fatal("invalid requests reached upstream")
	}
	w := check(http.MethodGet, local, http.StatusOK)
	if !bytes.Equal(w.Body.Bytes(), data) || w.Header().Get("Content-Type") != "image/gif" {
		t.Fatal("invalid original image body or MIME")
	}
	status = http.StatusFound
	check(http.MethodGet, local, http.StatusBadGateway)
	status = http.StatusOK
	data = []byte("<html>not an image</html>")
	check(http.MethodGet, local, http.StatusBadGateway)
	if calls != 3 {
		t.Fatalf("redirect followed or request retried: %d calls", calls)
	}
}

func TestWorkshopImageProxyFailureNeverGoesDirect(t *testing.T) {
	for _, kind := range []string{"http", "socks5"} {
		t.Run(kind, func(t *testing.T) {
			selector := &IPSelector{}
			selector.ApplySettings(true, "23.59.72.59", "")
			s := NewImageProxyServer(selector)
			s.port = 1234
			thumbnail := s.WorkshopThumbnailURL(nativeThumbnailFixtureURL, true)
			original := s.GetProxyUrl(nativeThumbnailFixtureURL)
			old := s.thumbnails.imageRoute()
			if old.preferredIP(selector, true) == "" {
				t.Fatal("missing preferred IP fixture")
			}
			// Cache a direct response first. Its key must not match the proxy route.
			key := workshopThumbnailCacheKey{url: nativeThumbnailFixtureURL + "?" + workshopThumbnailCDNQuery}
			s.thumbnails.cache.Add(key, workshopThumbnailFrame{data: []byte("direct"), expires: time.Now().Add(time.Hour)})
			s.thumbnails.mcpCache.Add(key, workshopMCPImage{data: []byte("direct"), expires: time.Now().Add(time.Hour)})
			s.SetWorkshopProxyConfig(WorkshopProxyConfig{Enabled: true, Type: kind, Host: "proxy.invalid", Port: 8123})
			route := s.thumbnails.imageRoute()
			if route.err != nil || route.transport == nil || route.preferredIP(selector, true) != "" {
				t.Fatal("proxy did not supersede IP selection")
			}
			var calls atomic.Int32
			route.transport.DialContext = func(_ context.Context, _, address string) (net.Conn, error) {
				if address != "proxy.invalid:8123" {
					t.Errorf("unexpected target %q", address)
				}
				calls.Add(1)
				return nil, errors.New("private fixture error")
			}
			s.thumbnails.client.Transport = nativeThumbnailRoundTrip(func(*http.Request) (*http.Response, error) {
				t.Fatal("direct image transport used")
				return nil, nil
			})
			for target, serve := range map[string]http.HandlerFunc{thumbnail: s.thumbnails.serve, original: s.handleProxy} {
				w := httptest.NewRecorder()
				serve(w, httptest.NewRequest(http.MethodGet, target, nil))
				if w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "proxy.invalid") {
					t.Fatalf("expected a sanitized failure, got %d %q", w.Code, w.Body.String())
				}
			}
			_, _, err := s.thumbnails.fetchMCPImage(context.Background(), nativeThumbnailFixtureURL, "23.59.72.59", 256,
				func(context.Context, *url.URL, string) (*http.Response, error) {
					t.Fatal("direct MCP image transport used")
					return nil, nil
				})
			if err == nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "proxy.invalid") || calls.Load() != 3 {
				t.Fatalf("MCP failure or dial count unexpected: %v, %d", err, calls.Load())
			}
			s.SetWorkshopProxyConfig(WorkshopProxyConfig{})
			if current := s.thumbnails.imageRoute(); current.transport != nil || current.preferredIP(selector, true) != "23.59.72.59" {
				t.Fatal("original route not restored after disabling proxy")
			}
		})
	}
}

func TestWorkshopImageTransportCachedRoutes(t *testing.T) {
	// An unpinned route must use the normal dialer. Keep it offline and
	// distinguish it from a successful connection to the local cached IP.
	defaultTransport := http.DefaultTransport
	direct := defaultTransport.(*http.Transport).Clone()
	ordinary := errors.New("ordinary route")
	direct.DialContext = func(context.Context, string, string) (net.Conn, error) { return nil, ordinary }
	http.DefaultTransport = direct
	t.Cleanup(func() { http.DefaultTransport = defaultTransport })

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	for _, tc := range []struct {
		name, host, cached string
		enabled, pinned    bool
	}{
		{"images", "images.steamusercontent.com", "127.0.0.1", true, true},
		{"cdn", "cdn.steamusercontent.com", "127.0.0.1", true, true},
		{"empty", "images.steamusercontent.com", "", true, false},
		{"disabled", "images.steamusercontent.com", "127.0.0.1", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			selector := &IPSelector{cachedBestIP: tc.cached}
			tr, err := NewWorkshopImageTransport(WorkshopProxyConfig{}, selector, tc.enabled)
			if err != nil {
				t.Fatal(err)
			}
			defer tr.CloseIdleConnections()
			if selector.selection != nil || selector.ipOptionsLoad != nil || selector.cachedBestIP != tc.cached {
				t.Fatal("image started IP selection")
			}
			if tr.TLSClientConfig != nil && tr.TLSClientConfig.InsecureSkipVerify {
				t.Fatal("TLS verification disabled")
			}
			conn, err := tr.DialContext(t.Context(), "tcp", net.JoinHostPort(tc.host, port))
			if !tc.pinned {
				if !errors.Is(err, ordinary) {
					t.Fatalf("expected normal dial, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if conn.RemoteAddr().String() != listener.Addr().String() {
				t.Fatal("did not use the cached IP and original port")
			}
		})
	}
}
