package network

import (
	"bufio"
	"crypto/subtle"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ImageProxyServer 提供本地图片代理服务
type ImageProxyServer struct {
	server     *http.Server
	port       int
	selector   *IPSelector
	thumbnails *workshopThumbnailProxy
}

func NewImageProxyServer(selector *IPSelector) *ImageProxyServer {
	return &ImageProxyServer{
		selector:   selector,
		thumbnails: newWorkshopThumbnailProxy(selector),
	}
}

// Start 启动代理服务器
func (s *ImageProxyServer) Start() error {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}

	s.port = listener.Addr().(*net.TCPAddr).Port
	fmt.Printf("[Proxy] Started image proxy on port %d\n", s.port)

	mux := http.NewServeMux()
	mux.HandleFunc("/proxy", s.handleProxy)
	mux.HandleFunc("/thumbnail", s.thumbnails.serve)

	s.server = &http.Server{
		Handler: mux,
	}

	go func() {
		if err := s.server.Serve(listener); err != nil && err != http.ErrServerClosed {
			fmt.Printf("[Proxy] Server error: %v\n", err)
		}
	}()

	return nil
}

// Close releases the session's loopback listener and its proxy connection pool.
func (s *ImageProxyServer) Close() error {
	if s.server == nil {
		return nil
	}
	err := s.server.Close()
	if route := s.thumbnails.imageRoute(); route.transport != nil {
		route.transport.CloseIdleConnections()
	}
	return err
}

// IsLocalPort identifies the loopback listener to prevent proxying it to itself.
func (s *ImageProxyServer) IsLocalPort(port int) bool {
	return s != nil && port > 0 && port == s.port
}

// WorkshopImageBaseURL is valid only for this app session. The caller must
// URL-encode the original Steam image URL before appending it.
func (s *ImageProxyServer) WorkshopImageBaseURL() string {
	if s == nil || s.port <= 0 || s.port > 65535 || s.thumbnails == nil {
		return ""
	}
	return "http://127.0.0.1:" + strconv.Itoa(s.port) + "/proxy?token=" + s.thumbnails.token + "&url="
}

// GetProxyUrl never exposes a raw remote URL when the listener is unavailable.
func (s *ImageProxyServer) GetProxyUrl(source string) string {
	base := s.WorkshopImageBaseURL()
	if base == "" || !IsWorkshopImageURL(source) {
		return ""
	}
	return base + url.QueryEscape(source)
}

// WorkshopThumbnailURL provides a bounded Steam thumbnail for a known-large list cover.
func (s *ImageProxyServer) WorkshopThumbnailURL(source string, preferIP bool) string {
	return s.thumbnails.url(s.port, source, preferIP)
}

// IsWorkshopImageURL allows original previews with Steam image sizing parameters.
// MCP and reduced covers additionally require a canonical, query-free UGC path.
func IsWorkshopImageURL(source string) bool {
	if len(source) > 2048 {
		return false
	}
	target, err := url.Parse(source)
	return err == nil && target.Scheme == "https" && target.User == nil &&
		target.Fragment == "" && target.Path != "" && isWorkshopThumbnailHost(strings.ToLower(target.Host))
}

// Shared session check for both image endpoints. Do not expose the request
// URL, which contains the session token, in error responses or logs.
func (s *workshopThumbnailProxy) imageParams(w http.ResponseWriter, r *http.Request) url.Values {
	if len(r.URL.RawQuery) > 8192 {
		http.NotFound(w, r)
		return nil
	}
	host, _, hostErr := net.SplitHostPort(r.Host)
	params, queryErr := url.ParseQuery(r.URL.RawQuery)
	if hostErr != nil || host != "127.0.0.1" || queryErr != nil || len(params["token"]) != 1 ||
		subtle.ConstantTimeCompare([]byte(params.Get("token")), []byte(s.token)) != 1 {
		http.NotFound(w, r)
		return nil
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return nil
	}
	return params
}

func (s *ImageProxyServer) handleProxy(w http.ResponseWriter, r *http.Request) {
	params := s.thumbnails.imageParams(w, r)
	if params == nil {
		return
	}
	source := params.Get("url")
	if len(params) != 2 || len(params["url"]) != 1 || !IsWorkshopImageURL(source) {
		http.Error(w, "Invalid image parameters", http.StatusBadRequest)
		return
	}
	target, _ := url.Parse(source)
	route := s.thumbnails.imageRoute()
	resp, err := s.thumbnails.fetch(r.Context(), target, route, route.preferredIP(s.selector, true), 30*time.Second)
	if err != nil {
		http.Error(w, "Image unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	// A redirect must never reach the WebView. Forward only actual images and
	// build fresh response headers, excluding Location, cookies and credentials.
	if resp.StatusCode != http.StatusOK {
		http.Error(w, "Image unavailable", http.StatusBadGateway)
		return
	}
	body := bufio.NewReader(resp.Body)
	header, _ := body.Peek(512)
	mime := http.DetectContentType(header)
	if !strings.HasPrefix(mime, "image/") {
		http.Error(w, "Invalid image", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if resp.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	_, _ = io.Copy(w, body)
}
