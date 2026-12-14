package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"
)

type workshopMCPImage struct {
	data    []byte
	mime    string
	expires time.Time
}

// WorkshopMCPImageSource canonicalizes image links accepted by the fetcher.
func WorkshopMCPImageSource(source string) (string, bool) {
	target, ok := canonicalWorkshopThumbnailURL(source)
	if !ok {
		return "", false
	}
	return target.String(), true
}

// FetchWorkshopMCPImage returns a bounded still preview from a Steam CDN URL
// obtained from validated Workshop metadata.
func (s *ImageProxyServer) FetchWorkshopMCPImage(ctx context.Context, source string, preferIP bool, edge int) ([]byte, string, error) {
	var ip string
	if preferIP && s.selector != nil && s.thumbnails.imageRoute().transport == nil {
		candidate := s.selector.workshopMCPPreferredIP(ctx)
		if addr, err := netip.ParseAddr(candidate); err == nil && isPublicWorkshopIP(addr) {
			ip = addr.Unmap().String()
		}
	}
	return s.thumbnails.fetchMCPImage(ctx, source, ip, edge, requestWorkshopMCPImage)
}

func (s *IPSelector) workshopMCPPreferredIP(ctx context.Context) string {
	s.mu.RLock()
	ip, pending := s.bestIPLocked(), s.selection
	s.mu.RUnlock()
	if ip != "" || pending == nil {
		return ip
	}

	// Share an ongoing desktop selection without starting another speed test.
	timer := time.NewTimer(1500 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-pending.done:
		return s.GetCachedBestIP()
	case <-timer.C:
		return s.GetCachedBestIP()
	case <-ctx.Done():
		return ""
	}
}

func (s *workshopThumbnailProxy) fetchMCPImage(ctx context.Context, source, ip string, edge int, fetch func(context.Context, *url.URL, string) (*http.Response, error)) ([]byte, string, error) {
	target, ok := canonicalWorkshopThumbnailURL(source)
	if !ok || (edge != workshopThumbnailEdge && edge != 960) {
		return nil, "", errors.New("unsupported Workshop preview")
	}
	// Selection may have finished after a proxy change. Snapshot again before
	// fetching. Only canonical HTTPS Steam URLs reach the proxy, with no local
	// DNS lookup, preferred endpoint or direct fallback.
	route := s.imageRoute()
	if route.transport != nil {
		ip = ""
		fetch = func(ctx context.Context, target *url.URL, _ string) (*http.Response, error) {
			resp, err := s.fetch(ctx, target, route, "", workshopThumbnailFetchTimeout)
			if err != nil {
				return nil, WorkshopProxyError(err)
			}
			return resp, nil
		}
	}
	dimension := strconv.Itoa(edge)
	target.RawQuery = "imw=" + dimension + "&imh=" + dimension + "&ima=fit&impolicy=Letterbox"
	ctx, cancel := context.WithTimeout(ctx, workshopThumbnailFetchTimeout+workshopThumbnailFrameTimeout)
	defer cancel()
	select {
	case s.requests <- struct{}{}:
		defer func() { <-s.requests }()
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	if ip != "" {
		preferredCtx, stopPreferred := context.WithTimeout(ctx, 5*time.Second)
		data, mime, retry, err := s.readMCPImage(preferredCtx, target, ip, edge, route.generation, fetch)
		stopPreferred()
		if !retry || ctx.Err() != nil {
			return data, mime, err
		}
	}
	data, mime, _, err := s.readMCPImage(ctx, target, "", edge, route.generation, fetch)
	return data, mime, err
}

func (s *workshopThumbnailProxy) readMCPImage(ctx context.Context, target *url.URL, ip string, edge int, generation uint64, fetch func(context.Context, *url.URL, string) (*http.Response, error)) ([]byte, string, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", false, err
	}
	key := workshopThumbnailCacheKey{url: target.String(), ip: ip, generation: generation}
	if cached, ok := s.mcpCache.Get(key); ok && time.Now().Before(cached.expires) {
		return cached.data, cached.mime, false, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	resp, err := fetch(ctx, target, ip)
	if err != nil {
		return nil, "", true, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode >= http.StatusInternalServerError {
		return nil, "", true, fmt.Errorf("Steam preview returned status %d", resp.StatusCode)
	}
	config, _, body, err := readWorkshopThumbnailHeader(resp)
	if err != nil {
		return nil, "", ctx.Err() != nil, err
	}
	mime, data, _, err := s.firstFrame(ctx, cancel, body, config, edge)
	if err != nil {
		return nil, "", errors.Is(err, context.DeadlineExceeded), err
	}
	s.mcpCache.Add(key, workshopMCPImage{data: data, mime: mime, expires: time.Now().Add(workshopThumbnailCacheAge)})
	return data, mime, false, nil
}

func requestWorkshopMCPImage(ctx context.Context, target *url.URL, preferredIP string) (*http.Response, error) {
	transport := &http.Transport{
		ForceAttemptHTTP2:     true,
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   4 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil || port != "443" || !isWorkshopThumbnailHost(host) {
				return nil, errors.New("invalid Steam preview endpoint")
			}
			dialer := net.Dialer{Timeout: 2 * time.Second}
			if preferredIP != "" {
				return dialer.DialContext(ctx, network, net.JoinHostPort(preferredIP, port))
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			dialErr := errors.New("Steam preview CDN has no reachable public address")
			for _, addr := range addresses {
				if !isPublicWorkshopIP(addr) {
					continue
				}
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.Unmap().String(), port))
				if err == nil {
					return conn, nil
				}
				dialErr = err
				if ctx.Err() != nil {
					break
				}
			}
			return nil, dialErr
		},
	}
	return requestWorkshopThumbnail(ctx, target, http.Client{Transport: transport})
}

var specialWorkshopIPRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}

var globalWorkshopIPv6 = netip.MustParsePrefix("2000::/3")

func isPublicWorkshopIP(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.Zone() != "" || (addr.Is6() && !globalWorkshopIPv6.Contains(addr)) {
		return false
	}
	for _, reserved := range specialWorkshopIPRanges {
		if reserved.Contains(addr) {
			return false
		}
	}
	return true
}
