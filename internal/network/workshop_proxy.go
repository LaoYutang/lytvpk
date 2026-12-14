package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// WorkshopProxyConfig is copied for each operation. Credentials and URLs are
// deliberately not part of the settings exposed to Wails.
type WorkshopProxyConfig struct {
	Enabled bool   `json:"enabled"`
	Type    string `json:"type"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
}

func (p WorkshopProxyConfig) Normalize() (WorkshopProxyConfig, error) {
	p.Type = strings.ToLower(strings.TrimSpace(p.Type))
	p.Host = strings.ToLower(strings.TrimSpace(p.Host))
	if !p.Enabled && p.Host == "" && p.Port == 0 {
		return WorkshopProxyConfig{Type: "http"}, nil
	}
	if p.Type != "http" && p.Type != "socks5" {
		return WorkshopProxyConfig{}, errors.New("请选择 HTTP 或 SOCKS5 代理")
	}
	if p.Port < 1 || p.Port > 65535 {
		return WorkshopProxyConfig{}, errors.New("代理端口必须为 1 到 65535 的整数")
	}
	if strings.HasPrefix(p.Host, "[") && strings.HasSuffix(p.Host, "]") && strings.Contains(p.Host, ":") {
		p.Host = p.Host[1 : len(p.Host)-1]
	}
	if ip, err := netip.ParseAddr(p.Host); err == nil {
		ip = ip.Unmap()
		if ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() || ip.String() == "255.255.255.255" {
			return WorkshopProxyConfig{}, errors.New("代理 IP 地址无效")
		}
		p.Host = ip.String()
	} else if !validWorkshopProxyName(p.Host) {
		return WorkshopProxyConfig{}, errors.New("代理地址只填写主机名或 IP，不含协议、账号、端口或路径")
	}
	return p, nil
}

func validWorkshopProxyName(host string) bool {
	if len(host) == 0 || len(host) > 253 || strings.Trim(host, "0123456789.") == "" {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

var errProxyAuth = errors.New("代理要求身份验证，请使用免认证代理")
var errProxyTarget = errors.New("不能通过工坊代理访问本机或无效地址")

// Apply only modifies a fresh transport. Never reuse an IP-pinning or workshop
// DNS dialer: the TCP peer here is the proxy. CONNECT and SOCKS5 receive the
// original target hostname, including when an HTTP redirect is followed.
func (p WorkshopProxyConfig) Apply(tr *http.Transport) error {
	if !p.Enabled {
		return nil
	}
	p, err := p.Normalize()
	if err != nil {
		tr.Proxy = func(*http.Request) (*url.URL, error) { return nil, err }
		return err
	}
	proxyURL := &url.URL{Scheme: p.Type, Host: net.JoinHostPort(p.Host, strconv.Itoa(p.Port))}
	tr.Proxy = func(req *http.Request) (*url.URL, error) {
		host := strings.ToLower(strings.TrimSuffix(req.URL.Hostname(), "."))
		if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || req.URL.User != nil || strings.EqualFold(req.URL.Host, proxyURL.Host) {
			return nil, errProxyTarget
		}
		if ip, e := netip.ParseAddr(host); e == nil {
			ip = ip.Unmap()
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() {
				return nil, errProxyTarget
			}
		}
		return proxyURL, nil
	}
	tr.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	tr.DialTLSContext = nil
	tr.DialTLS = nil
	tr.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, resp *http.Response) error {
		if resp.StatusCode == http.StatusProxyAuthRequired {
			return errProxyAuth
		}
		return nil
	}
	return nil
}

// Never include a request URL, proxy address or upstream response in the error.
func WorkshopProxyError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, errProxyAuth) {
		return errProxyAuth
	}
	if errors.Is(err, errProxyTarget) {
		return errProxyTarget
	}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout() {
		return errors.New("工坊代理请求超时，请检查代理连接")
	}
	return errors.New("工坊代理请求失败，请检查代理类型、地址、端口及目标服务")
}

// CheckWorkshopProxy checks actual public endpoints without accepting a test
// URL from the UI, warming a task cache or running the direct-IP speed test.
func CheckWorkshopProxy(ctx context.Context, proxy WorkshopProxyConfig) error {
	proxy.Enabled = true
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if err := proxy.Apply(tr); err != nil {
		return err
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	endpoint := EndpointsForAPILine(APILinePrimary).WorkshopBaseURL + "/list?page=1&sort=trend"
	if err := probeWorkshopEndpoint(ctx, client, endpoint, false); err != nil {
		return fmt.Errorf("工坊主线路测试失败：%w", err)
	}
	if err := probeWorkshopEndpoint(ctx, client, steamCDNSpeedTestURL, true); err != nil {
		return fmt.Errorf("Steam CDN 测试失败：%w", err)
	}
	return nil
}

func probeWorkshopEndpoint(ctx context.Context, client *http.Client, target string, cdn bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "LytVPK")
	if cdn {
		req.Header.Set("Range", "bytes=0-0")
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("Referer", "https://steamcommunity.com/")
	}
	resp, err := client.Do(req)
	if err != nil {
		return WorkshopProxyError(err)
	}
	defer resp.Body.Close()
	if cdn && resp.StatusCode == http.StatusPartialContent && strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes 0-0/") {
		var one [1]byte
		if _, err := io.ReadFull(resp.Body, one[:]); err != nil {
			return errors.New("Steam CDN 未返回测试数据")
		}
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("服务返回 HTTP %d", resp.StatusCode)
	}
	if cdn {
		return errors.New("节点未确认分段下载")
	}
	var result struct {
		Response struct {
			Items []json.RawMessage `json:"publishedfiledetails"`
		} `json:"response"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&result) != nil || result.Response.Items == nil {
		return errors.New("主线路返回的数据格式无效")
	}
	return nil
}
