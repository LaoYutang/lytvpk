package app

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"vpk-manager/internal/network"
)

// Explicit, opt-in smoke test. Only reads public Workshop metadata, a small
// thumbnail and one byte of a VPK. No real application profile or install path.
func TestWorkshopProxyLive(t *testing.T) {
	addr := os.Getenv("LYTVPK_TEST_MIXED_PROXY")
	if addr == "" {
		t.Skip("set LYTVPK_TEST_MIXED_PROXY to an HTTP/SOCKS5 mixed endpoint for live testing")
	}
	host, service, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal("invalid test endpoint")
	}
	port, err := strconv.Atoi(service)
	if err != nil {
		t.Fatal("invalid test port")
	}
	for _, kind := range []string{"http", "socks5"} {
		t.Run(kind, func(t *testing.T) {
			previous := network.GlobalIPSelector
			network.GlobalIPSelector = &network.IPSelector{}
			t.Cleanup(func() { network.GlobalIPSelector = previous; clearWorkshopAPICache() })
			a := newConfigTestApp(t)
			a.apiLine = network.APILineBackup
			a.proxyServer = network.NewImageProxyServer(network.GlobalIPSelector)
			if err := a.proxyServer.Start(); err != nil {
				t.Fatal(err)
			}
			defer a.proxyServer.Close()
			cfg := network.WorkshopProxyConfig{Enabled: true, Type: kind, Host: host, Port: port}
			ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
			defer cancel()
			a.ctx = ctx
			t.Run("draft", func(t *testing.T) {
				s, err := a.TestWorkshopProxy(cfg)
				if err != nil {
					t.Error(err)
				} else if s != "工坊主线路和 Steam CDN 连接成功" {
					t.Errorf("unexpected connection message: %q", s)
				} else {
					t.Log(s)
				}
				if a.GetWorkshopProxyConfig().Enabled {
					t.Fatal("draft went live")
				}
			})
			if err := a.SetWorkshopProxyConfig(cfg); err != nil {
				t.Fatal(err)
			}
			op := a.captureAPIOperation()
			if !op.clients.proxied || op.line != network.APILinePrimary {
				t.Fatal("expected proxied primary")
			}
			defer op.clients.transport.CloseIdleConnections()
			t.Run("search", func(t *testing.T) {
				list, err := a.FetchWorkshopList(WorkshopQueryOptions{Sort: "relevance", Page: 1, SearchText: "map"})
				if err != nil || len(list.Items) == 0 {
					t.Fatalf("empty search: %v", err)
				}
			})
			rows, err := a.fetchWorkshopListRawWithOperation(op, WorkshopQueryOptions{Sort: "trend", Page: 1})
			if err != nil {
				t.Fatal(err)
			}
			var id, source string
			for _, item := range rows.Response.PublishedFileDetails {
				if item.FileType != 0 || item.PublishedFileId == "" {
					continue
				}
				if source, _ = network.WorkshopMCPImageSource(item.PreviewUrl); source != "" {
					id = item.PublishedFileId
					break
				}
			}
			if id == "" {
				t.Fatal("no current Steam workshop preview available")
			}
			t.Log("proxied workshop list OK")
			t.Run("image-bridge", func(t *testing.T) {
				local := a.proxyServer.GetProxyUrl(source + "?imw=256&imh=256&ima=fit&impolicy=Letterbox")
				if !strings.HasPrefix(local, "http://127.0.0.1:") {
					t.Fatal("expected a local preview")
				}
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, local, nil)
				if err != nil {
					t.Fatal("invalid local preview")
				}
				client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: stopAPIRedirect}
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal("local preview request failed")
				}
				defer resp.Body.Close()
				head := make([]byte, 512)
				n, _ := io.ReadFull(resp.Body, head)
				mime := http.DetectContentType(head[:n])
				if resp.StatusCode != http.StatusOK || !strings.HasPrefix(mime, "image/") || resp.Header.Get("Content-Type") != mime {
					t.Fatalf("unusable preview: %d %q", resp.StatusCode, mime)
				}
				t.Logf("preview %s over loopback", mime)
			})
			t.Run("detail", func(t *testing.T) {
				detail, err := a.FetchWorkshopDetail(id)
				if err != nil || detail.PublishedFileId != id {
					t.Fatalf("detail: %v", err)
				}
			})
			t.Run("MCP-image", func(t *testing.T) {
				img, _, err := a.proxyServer.FetchWorkshopMCPImage(ctx, source, true, 256)
				if err != nil || len(img) == 0 {
					t.Fatalf("thumbnail: %v", err)
				}
				t.Logf("thumbnail %d bytes", len(img))
			})
			t.Run("parse-and-VPK", func(t *testing.T) {
				rows, err := a.fetchWorkshopDetailsWithOperation(op, "["+id+"]")
				if err != nil || len(rows) == 0 || !isWorkshopMCPDownloadURL(rows[0].FileUrl) {
					t.Fatalf("no supported Steam VPK returned: %v", err)
				}
				target := rows[0].FileUrl
				client, err := newWorkshopTransferClient(cfg, "", target, true)
				if err != nil {
					t.Fatal(err)
				}
				defer client.CloseIdleConnections()
				// A Steam edge can refuse HEAD (even 404) while serving GET.
				// Use the real optional size probe, then require a valid byte range.
				size, err := client.getFileSize(ctx, target)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("HEAD size %d (zero means unknown)", size)
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
				if err != nil {
					t.Fatal("bad CDN URL")
				}
				req.Header.Set("Range", "bytes=0-0")
				req.Header.Set("Accept-Encoding", "identity")
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				if resp.StatusCode != 206 || !strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes 0-0/") {
					t.Fatalf("range returned HTTP %d", resp.StatusCode)
				}
				if _, err := io.ReadFull(resp.Body, make([]byte, 1)); err != nil {
					t.Fatal("empty range")
				}
				_, _, total, err := parseByteContentRange(resp.Header.Get("Content-Range"))
				if err != nil || total <= 0 || size < 0 || (size > 0 && size != total) {
					t.Fatal("mismatched VPK size")
				}
				t.Logf("VPK HTTP 206, byte range OK, total %d", total)
			})
		})
	}
}
