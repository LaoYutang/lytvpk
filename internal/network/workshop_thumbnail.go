package network

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
)

const (
	workshopThumbnailEdge        = 256
	workshopThumbnailMaxBytes    = 8 << 20
	workshopThumbnailHeaderBytes = 128 << 10
	workshopThumbnailCDNQuery    = "imw=256&imh=256&ima=fit&impolicy=Letterbox"

	workshopThumbnailRequests        = 6
	workshopThumbnailFrameWorkers    = 2
	workshopThumbnailFrameBytes      = 4 << 20
	workshopThumbnailFrameEdge       = 4096
	workshopThumbnailFramePixels     = 4 << 20
	workshopThumbnailFetchTimeout    = 10 * time.Second
	workshopThumbnailFrameTimeout    = 2 * time.Second
	workshopThumbnailFrameCacheCount = 16
	workshopThumbnailFrameOutput     = 512 << 10
	workshopThumbnailCacheAge        = time.Hour
)

var workshopThumbnailUGCPath = regexp.MustCompile(`^/ugc/[0-9]{1,20}/[0-9a-fA-F]{40}/?$`)

type workshopThumbnailFrame struct {
	data    []byte
	expires time.Time
}

type workshopThumbnailCacheKey struct {
	url        string
	ip         string
	generation uint64
}

type workshopThumbnailProxy struct {
	token    string
	selector *IPSelector
	client   *http.Client

	requests chan struct{}
	frames   chan struct{}
	cache    *lru.Cache[workshopThumbnailCacheKey, workshopThumbnailFrame]
	mcpCache *lru.Cache[workshopThumbnailCacheKey, workshopMCPImage]

	mu                 sync.Mutex
	route              workshopImageRoute
	preferredIP        string
	preferredTransport *http.Transport
}

func newWorkshopThumbnailProxy(selector *IPSelector) *workshopThumbnailProxy {
	cache, _ := lru.New[workshopThumbnailCacheKey, workshopThumbnailFrame](workshopThumbnailFrameCacheCount)
	mcpCache, _ := lru.New[workshopThumbnailCacheKey, workshopMCPImage](workshopThumbnailFrameCacheCount)
	return &workshopThumbnailProxy{
		requests: make(chan struct{}, workshopThumbnailRequests),
		frames:   make(chan struct{}, workshopThumbnailFrameWorkers),
		cache:    cache,
		mcpCache: mcpCache,
		token:    rand.Text(),
		selector: selector,
		client:   &http.Client{Timeout: workshopThumbnailFetchTimeout},
	}
}

func canonicalWorkshopThumbnailURL(source string) (*url.URL, bool) {
	if len(source) > 512 {
		return nil, false
	}
	parsed, err := url.Parse(source)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.RawPath != "" ||
		parsed.Fragment != "" || parsed.RawQuery != "" || parsed.ForceQuery ||
		!workshopThumbnailUGCPath.MatchString(parsed.Path) {
		return nil, false
	}
	parsed.Host = strings.ToLower(parsed.Host)
	if !isWorkshopThumbnailHost(parsed.Host) {
		return nil, false
	}
	parsed.Path = strings.TrimSuffix(parsed.Path, "/") + "/"
	return parsed, true
}

func isWorkshopThumbnailHost(host string) bool {
	return host == "images.steamusercontent.com" || host == "cdn.steamusercontent.com"
}

func (s *workshopThumbnailProxy) url(port int, source string, preferIP bool) string {
	canonical, ok := canonicalWorkshopThumbnailURL(source)
	if !ok || port <= 0 || port > 65535 {
		return ""
	}
	params := url.Values{"token": {s.token}, "url": {canonical.String()}}
	if preferIP {
		params.Set("preferred", "1")
	}
	return "http://127.0.0.1:" + strconv.Itoa(port) + "/thumbnail?" + params.Encode()
}

func (s *workshopThumbnailProxy) serve(w http.ResponseWriter, r *http.Request) {
	params := s.imageParams(w, r)
	if params == nil {
		return
	}
	preferred := params["preferred"]
	target, ok := canonicalWorkshopThumbnailURL(params.Get("url"))
	if !ok || len(params["url"]) != 1 || len(preferred) > 1 ||
		(len(preferred) == 1 && preferred[0] != "1") || len(params) != 2+len(preferred) {
		http.Error(w, "Invalid thumbnail parameters", http.StatusBadRequest)
		return
	}
	target.RawQuery = workshopThumbnailCDNQuery
	route := s.imageRoute()
	ip := route.preferredIP(s.selector, len(preferred) == 1)
	key := workshopThumbnailCacheKey{url: target.String(), ip: ip, generation: route.generation}
	// Include time spent waiting for a request slot in the total budget.
	ctx, cancel := context.WithTimeout(r.Context(), workshopThumbnailFetchTimeout+workshopThumbnailFrameTimeout)
	defer cancel()
	select {
	case s.requests <- struct{}{}:
		defer func() { <-s.requests }()
	case <-ctx.Done():
		if r.Context().Err() == nil {
			http.Error(w, "Thumbnail unavailable", http.StatusBadGateway)
		}
		return
	}
	if frame, ok := s.cache.Get(key); ok && time.Now().Before(frame.expires) {
		writeWorkshopThumbnail(w, "image/png", frame.data)
		return
	}

	resp, err := s.fetch(ctx, target, route, ip, workshopThumbnailFetchTimeout)
	if err == nil {
		var mime string
		var data []byte
		var static bool
		mime, data, static, err = s.readThumbnail(ctx, cancel, resp)
		resp.Body.Close()
		if err == nil && ctx.Err() == nil {
			if static {
				s.cache.Add(key, workshopThumbnailFrame{data: data, expires: time.Now().Add(workshopThumbnailCacheAge)})
			}
			writeWorkshopThumbnail(w, mime, data)
			return
		}
	}
	if r.Context().Err() == nil {
		http.Error(w, "Thumbnail unavailable", http.StatusBadGateway)
	}
}

func writeWorkshopThumbnail(w http.ResponseWriter, mime string, data []byte) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

// A request retains one immutable route, even across a settings change.
type workshopImageRoute struct {
	generation uint64
	transport  *http.Transport
	err        error
}

func newWorkshopImageRoute(config WorkshopProxyConfig) workshopImageRoute {
	var next workshopImageRoute
	if config.Enabled {
		next.transport = http.DefaultTransport.(*http.Transport).Clone()
		next.err = config.Apply(next.transport)
	}
	return next
}

func (s *ImageProxyServer) SetWorkshopProxyConfig(config WorkshopProxyConfig) {
	next := newWorkshopImageRoute(config)
	t := s.thumbnails
	t.mu.Lock()
	old := t.route
	next.generation = old.generation + 1
	t.route = next
	t.mu.Unlock()
	if old.transport != nil {
		old.transport.CloseIdleConnections()
	}
}

func (s *workshopThumbnailProxy) imageRoute() workshopImageRoute {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.route
}

func (route workshopImageRoute) preferredIP(selector *IPSelector, preferIP bool) string {
	if preferIP && route.transport == nil && selector != nil {
		return selector.GetCachedBestIP()
	}
	return ""
}

func (s *workshopThumbnailProxy) fetch(ctx context.Context, target *url.URL, route workshopImageRoute, ip string, timeout time.Duration) (*http.Response, error) {
	if route.err != nil {
		return nil, route.err
	}
	client := *s.client
	client.Timeout = timeout
	if route.transport != nil {
		client.Transport = route.transport
	} else if ip != "" && client.Transport == nil {
		client.Transport = s.transportForPreferredIP(ip)
	}
	return requestWorkshopThumbnail(ctx, target, client)
}

func requestWorkshopThumbnail(ctx context.Context, target *url.URL, client http.Client) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	// Identity keeps the upstream byte count and the bytes sent to the browser
	// under the same limit. The browser decodes the original thumbnail format.
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://steamcommunity.com/")
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client.Do(req)
}

func (s *workshopThumbnailProxy) transportForPreferredIP(ip string) *http.Transport {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.preferredTransport != nil {
		if s.preferredIP == ip {
			return s.preferredTransport
		}
		s.preferredTransport.CloseIdleConnections()
	}
	s.preferredIP = ip
	s.preferredTransport = newPreferredImageTransport(ip)
	return s.preferredTransport
}

// NewWorkshopImageTransport selects the same route as the browser without using
// its local HTTP endpoints or borrowing its connection pool. The caller owns
// the transport. An empty cache never starts or waits for IP selection.
func NewWorkshopImageTransport(config WorkshopProxyConfig, selector *IPSelector, preferIP bool) (*http.Transport, error) {
	route := newWorkshopImageRoute(config)
	if route.err != nil {
		return nil, route.err
	}
	if route.transport != nil {
		return route.transport, nil
	}
	if ip := route.preferredIP(selector, preferIP); ip != "" {
		return newPreferredImageTransport(ip), nil
	}
	return http.DefaultTransport.(*http.Transport).Clone(), nil
}

func newPreferredImageTransport(ip string) *http.Transport {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		ForceAttemptHTTP2:   true,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err == nil && isWorkshopThumbnailHost(host) {
				address = net.JoinHostPort(ip, port)
			}
			return dialer.DialContext(ctx, network, address)
		},
	}
}

func (s *workshopThumbnailProxy) readThumbnail(ctx context.Context, cancelFetch context.CancelFunc, resp *http.Response) (string, []byte, bool, error) {
	config, format, body, err := readWorkshopThumbnailHeader(resp)
	if err != nil {
		return "", nil, false, err
	}
	if resp.ContentLength > workshopThumbnailMaxBytes || max(config.Width, config.Height) > workshopThumbnailEdge {
		return s.firstFrame(ctx, cancelFetch, body, config, workshopThumbnailEdge)
	}

	// Read before committing a 200 to WebView. Unknown lengths only need one
	// extra byte to prove overflow. If they overflow, reuse the bytes in memory.
	if resp.ContentLength >= 0 {
		data := make([]byte, resp.ContentLength)
		_, err := io.ReadFull(body, data)
		return "image/" + format, data, false, err
	}
	data, err := io.ReadAll(io.LimitReader(body, workshopThumbnailMaxBytes+1))
	if err != nil {
		return "", nil, false, err
	}
	if len(data) > workshopThumbnailMaxBytes {
		return s.firstFrame(ctx, cancelFetch, bytes.NewReader(data), config, workshopThumbnailEdge)
	}
	return "image/" + format, data, false, nil
}

func readWorkshopThumbnailHeader(resp *http.Response) (image.Config, string, io.Reader, error) {
	if resp.StatusCode != http.StatusOK {
		return image.Config{}, "", nil, fmt.Errorf("Steam thumbnail returned status %d", resp.StatusCode)
	}
	if encoding := resp.Header.Get("Content-Encoding"); encoding != "" && !strings.EqualFold(encoding, "identity") {
		return image.Config{}, "", nil, fmt.Errorf("unexpected Steam thumbnail encoding")
	}

	// Inspect actual bytes even for an oversized Content-Length. A valid image
	// may have a small first frame, and the header bytes can be replayed.
	var input io.Reader = resp.Body
	if resp.ContentLength >= 0 {
		input = io.LimitReader(input, resp.ContentLength)
	}
	var header bytes.Buffer
	probe := io.TeeReader(io.LimitReader(input, workshopThumbnailHeaderBytes), &header)
	config, format, err := image.DecodeConfig(probe)
	if err != nil {
		return image.Config{}, "", nil, fmt.Errorf("read Steam thumbnail header: %w", err)
	}
	if format != "gif" && format != "jpeg" && format != "png" {
		return image.Config{}, "", nil, fmt.Errorf("unsupported Steam thumbnail format: %s", format)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return image.Config{}, "", nil, fmt.Errorf("invalid Steam thumbnail dimensions: %dx%d", config.Width, config.Height)
	}
	return config, format, io.MultiReader(bytes.NewReader(header.Bytes()), input), nil
}

func (s *workshopThumbnailProxy) firstFrame(ctx context.Context, cancelFetch context.CancelFunc, body io.Reader, config image.Config, targetEdge int) (string, []byte, bool, error) {
	if max(config.Width, config.Height) > workshopThumbnailFrameEdge ||
		config.Width*config.Height > workshopThumbnailFramePixels {
		return "", nil, false, fmt.Errorf("Steam thumbnail exceeds first-frame pixel limit")
	}

	ctx, cancel := context.WithTimeout(ctx, workshopThumbnailFrameTimeout)
	defer cancel()
	select {
	case s.frames <- struct{}{}:
		defer func() { <-s.frames }()
	case <-ctx.Done():
		return "", nil, false, ctx.Err()
	}

	// Cancel the original HTTP stream if a read gets stuck. The reader also
	// checks the deadline while the decoder works through buffered bytes.
	stop := context.AfterFunc(ctx, cancelFetch)
	defer stop()
	input := workshopThumbnailContextReader{ctx: ctx, body: io.LimitReader(body, workshopThumbnailFrameBytes)}
	// Go's registered GIF decoder reads and decodes only the first frame.
	src, _, err := image.Decode(input)
	if err != nil {
		return "", nil, false, fmt.Errorf("decode Steam thumbnail first frame: %w", err)
	}

	// A GIF's first frame may occupy only a sub-rectangle of its logical
	// canvas. Keep transparent margins and fit the canvas without stretching.
	edge := max(targetEdge, max(config.Width, config.Height))
	width := max(1, config.Width*targetEdge/edge)
	height := max(1, config.Height*targetEdge/edge)
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	bounds := src.Bounds()
	for y := range height {
		if err := ctx.Err(); err != nil {
			return "", nil, false, err
		}
		for x := range width {
			point := image.Pt((2*x+1)*config.Width/(2*width), (2*y+1)*config.Height/(2*height))
			if point.In(bounds) {
				dst.Set(x, y, src.At(point.X, point.Y))
			}
		}
	}
	var encoded bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&encoded, dst); err != nil {
		return "", nil, false, err
	}
	mime := "image/png"
	if encoded.Len() > workshopThumbnailFrameOutput && targetEdge > workshopThumbnailEdge {
		encoded.Reset()
		if err := jpeg.Encode(&encoded, dst, &jpeg.Options{Quality: 82}); err != nil {
			return "", nil, false, err
		}
		mime = "image/jpeg"
	}
	if err := ctx.Err(); err != nil {
		return "", nil, false, err
	}
	if encoded.Len() > workshopThumbnailFrameOutput {
		return "", nil, false, fmt.Errorf("Steam thumbnail exceeds first-frame output limit")
	}
	return mime, encoded.Bytes(), true, nil
}

type workshopThumbnailContextReader struct {
	ctx  context.Context
	body io.Reader
}

func (r workshopThumbnailContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.body.Read(p)
}
