package network

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/panjf2000/ants/v2"
)

func TestWorkshopProxyValidationAndRoute(t *testing.T) {
	for _, tc := range []struct {
		host, kind string
		port       int
	}{
		{"", "http", 80}, {"x@y", "http", 80}, {"-broken.example", "http", 80}, {"host/path", "http", 80}, {"http://user:pass@example.org", "http", 80}, {"1.2.3.999", "http", 80}, {"127.0.0.1:80", "http", 80}, {"::", "http", 80}, {"0.0.0.0", "http", 80}, {"host", "http", 0}, {"host", "socks5", 65536}, {"host", "https", 443}, {"host", "", 80},
	} {
		p := WorkshopProxyConfig{Enabled: true, Host: tc.host, Type: tc.kind, Port: tc.port}
		tr := &http.Transport{}
		if err := p.Apply(tr); err == nil {
			t.Errorf("accepted %+v", tc)
			continue
		}
		if _, err := tr.Proxy(nil); err == nil {
			t.Fatal("invalid active proxy allowed direct connection")
		}
	}
	for _, kind := range []string{"http", "socks5"} {
		p := WorkshopProxyConfig{Enabled: true, Host: " [::1] ", Type: kind, Port: 1080}
		tr := &http.Transport{}
		if err := p.Apply(tr); err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest("GET", "https://example.org/test", nil)
		target, err := tr.Proxy(req)
		if err != nil || target.String() != kind+"://[::1]:1080" || req.URL.Host != "example.org" {
			t.Fatalf("wrong route %v, %v", target, err)
		}
		for _, host := range []string{"localhost", "app.localhost.", "127.0.0.1:19528", "[::1]", "[::ffff:127.0.0.1]", "10.0.0.1"} {
			req, _ := http.NewRequest("GET", "https://"+host, nil)
			if _, err := tr.Proxy(req); err == nil {
				t.Errorf("forwarded local request to %s", host)
			}
		}
	}
}

func TestWorkshopProxyCDNEmptyResponseMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes 0-0/10")
		w.WriteHeader(http.StatusPartialContent)
	}))
	defer server.Close()
	err := probeWorkshopEndpoint(t.Context(), server.Client(), server.URL, true)
	if err == nil || err.Error() != "Steam CDN 未返回测试数据" {
		t.Fatalf("unexpected CDN message: %v", err)
	}
}

func TestWorkshopProxyConnectNoDirectFallback(t *testing.T) {
	requests := make(chan string, 4)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.Host
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	defer proxy.Close()
	p := WorkshopProxyConfig{Enabled: true, Type: "http", Host: "127.0.0.1", Port: proxy.Listener.Addr().(*net.TCPAddr).Port}
	err := CheckWorkshopProxy(t.Context(), p)
	if !errors.Is(err, errProxyAuth) || strings.Contains(err.Error(), p.Host) {
		t.Fatalf("wanted safe auth error, got %v", err)
	}
	close(requests)
	var got []string
	for v := range requests {
		got = append(got, v)
	}
	if len(got) != 1 || got[0] != "CONNECT l4d2-workshop-api.laoyutang.cn:443" {
		t.Fatalf("unexpected destination: %v", got)
	}
}

func TestWorkshopProxySOCKS5RemoteHostname(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan error, 1)
	if err := ants.Submit(func() {
		done <- func() error {
			c, err := listener.Accept()
			if err != nil {
				return err
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(5 * time.Second))
			var b [260]byte
			if _, err := io.ReadFull(c, b[:3]); err != nil || string(b[:3]) != "\x05\x01\x00" {
				return errors.New("expected SOCKS5 no-auth greeting")
			}
			if _, err := c.Write([]byte{5, 0}); err != nil {
				return err
			}
			if _, err := io.ReadFull(c, b[:5]); err != nil || string(b[:4]) != "\x05\x01\x00\x03" {
				return errors.New("expected domain name, no local DNS lookup")
			}
			n := int(b[4])
			if _, err := io.ReadFull(c, b[:n+2]); err != nil {
				return err
			}
			if string(b[:n]) != "unresolvable.invalid" || b[n] != 1 || b[n+1] != 187 {
				return fmt.Errorf("unexpected destination %q", b[:n])
			}
			_, err = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
			return err
		}()
	}); err != nil {
		t.Fatal(err)
	}
	p := WorkshopProxyConfig{Enabled: true, Type: "socks5", Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}
	tr := &http.Transport{}
	if err := p.Apply(tr); err != nil {
		t.Fatal(err)
	}
	client := http.Client{Transport: tr, Timeout: 5 * time.Second}
	if resp, err := client.Get("https://unresolvable.invalid/"); err == nil {
		resp.Body.Close()
		t.Fatal("unexpected response")
	}
	listener.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestWorkshopProxyPausesSelectionAndStaleLoads(t *testing.T) {
	s := &IPSelector{}
	s.mu.Lock()
	selection := s.beginSelectionLocked(context.Background())
	s.mu.Unlock()
	_, err := s.getIPOptionsContext(t.Context(), func(ctx context.Context, _ APILine) ([]IPOption, error) {
		s.SetProxyActive(true)
		if ctx.Err() == nil {
			t.Fatal("still loading while proxied")
		}
		return []IPOption{{IP: "1.2.3.4"}}, nil
	})
	if !errors.Is(err, context.Canceled) || s.ipOptionsLoaded || s.IsSelecting() {
		t.Fatal("stale load published")
	}
	if _, err := s.finishSelection(selection, "1.2.3.4", 4); err == nil || s.cachedBestIP != "" {
		t.Fatal("stale selection published")
	}
	if _, err := s.RetestBestIP(t.Context(), nil); err == nil {
		t.Fatal("manual retest allowed")
	}
	if _, err := s.getIPOptionsContext(t.Context(), nil); err == nil {
		t.Fatal("candidate query allowed")
	}
	s.ApplySettings(true, "1.2.3.4", "")
	if s.GetBestIP("") != "" || s.GetCachedBestIPOption().IP != "" {
		t.Fatal("fixed IP used while proxied")
	}
	s.SetProxyActive(false)
	if s.GetBestIP("") != "1.2.3.4" {
		t.Fatal("saved fixed IP not restored")
	}
}
