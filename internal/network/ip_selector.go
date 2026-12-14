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
	"strings"
	"sync"
	"time"
)

const (
	steamCDNDomain          = "cdn.steamusercontent.com"
	uncategorizedIPCategory = "未分类"
	builtinIPCategory       = "内置"
	customIPCategory        = "自定义"
	manualIPTag             = "手动"
)

type IPOption struct {
	IP        string `json:"ip"`
	Category  string `json:"category"`
	Recommend string `json:"recommend,omitempty"`
}

func (option IPOption) hasRecommendTag(tag string) bool {
	if tag == "" {
		return false
	}
	for name := range strings.SplitSeq(option.Recommend, ",") {
		if strings.TrimSpace(name) == tag {
			return true
		}
	}
	return false
}

// Embedded Steam CDN IP list (Fallback)
var defaultSteamCDNIPs = []string{
	"23.59.72.59",
	"23.59.72.42",
	"23.206.175.162",
	"23.206.175.170",
	"23.55.51.221",
	"23.67.75.74",
}

func defaultIPOptions() []IPOption {
	options := make([]IPOption, 0, len(defaultSteamCDNIPs))
	for _, ip := range defaultSteamCDNIPs {
		options = append(options, IPOption{IP: ip, Category: builtinIPCategory})
	}
	return options
}

func decodeIPOptions(body io.Reader) ([]IPOption, error) {
	var options []IPOption
	if err := json.NewDecoder(body).Decode(&options); err != nil {
		return nil, err
	}
	return normalizeIPOptions(options), nil
}

func normalizeIPOptions(options []IPOption) []IPOption {
	normalized := make([]IPOption, 0, len(options))
	seen := make(map[string]int, len(options))
	for _, option := range options {
		address, err := netip.ParseAddr(strings.TrimSpace(option.IP))
		if err != nil || address.Zone() != "" {
			continue
		}
		option.IP = address.Unmap().String()
		option.Recommend = strings.TrimSpace(option.Recommend)
		if index, exists := seen[option.IP]; exists {
			if option.Recommend != "" {
				previous := &normalized[index]
				previous.Recommend = strings.Trim(previous.Recommend+","+option.Recommend, ",")
			}
			continue
		}

		option.Category = strings.TrimSpace(option.Category)
		if option.Category == "" {
			option.Category = uncategorizedIPCategory
		}
		seen[option.IP] = len(normalized)
		normalized = append(normalized, option)
	}
	return normalized
}

func ipOptionsToIPs(options []IPOption) []string {
	ips := make([]string, 0, len(options))
	for _, option := range options {
		ips = append(ips, option.IP)
	}
	return ips
}

func normalizeIPPoolAPILine(line APILine) APILine {
	normalized, err := NormalizeAPILine(string(line))
	if err != nil {
		return APILinePrimary
	}
	return normalized
}

func newIPPoolClient(line APILine) *http.Client {
	line = normalizeIPPoolAPILine(line)
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return &http.Client{
		Timeout: APIRequestTimeout(line, 5*time.Second),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return dialer.DialContext(ctx, "tcp4", addr)
			},
		},
	}
}

func fetchRemoteIPOptionsWithClient(ctx context.Context, domain string, line APILine, client *http.Client) ([]IPOption, error) {
	line = normalizeIPPoolAPILine(line)
	apiURL, err := url.Parse(EndpointsForAPILine(line).IPPoolURL)
	if err != nil {
		return nil, NewAPIRequestError(line, err)
	}
	query := apiURL.Query()
	query.Set("domain", domain)
	query.Set("format", "entries")
	apiURL.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL.String(), nil)
	if err != nil {
		return nil, NewAPIRequestError(line, err)
	}
	resp, err := client.Do(request)
	if err != nil {
		return nil, NewAPIRequestError(line, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, NewAPIStatusError(line, resp.StatusCode, resp.Header.Get("Retry-After"))
	}

	options, err := decodeIPOptions(resp.Body)
	if err != nil {
		return nil, NewAPIRequestError(line, err)
	}
	return options, nil
}

func fetchRemoteIPOptionsForLine(ctx context.Context, domain string, line APILine) ([]IPOption, error) {
	client := newIPPoolClient(line)
	defer client.CloseIdleConnections()
	return fetchRemoteIPOptionsWithClient(ctx, domain, line, client)
}

func fetchRemoteIPOptions(domain string) ([]IPOption, error) {
	return fetchRemoteIPOptionsForLine(context.Background(), domain, GlobalIPSelector.GetAPILine())
}

func fetchRemoteIPs(domain string) ([]string, error) {
	options, err := fetchRemoteIPOptions(domain)
	if err != nil {
		return nil, err
	}
	return ipOptionsToIPs(options), nil
}

func GetSteamCDNIPOptions() []IPOption {
	options, _ := GetSteamCDNIPOptionsContext(context.Background())
	return options
}

// GetSteamCDNIPOptionsContext returns both candidates and an API error when the
// built-in fallback was needed. Reading alone does not retry a failed cache.
func GetSteamCDNIPOptionsContext(ctx context.Context) ([]IPOption, error) {
	return GlobalIPSelector.getCurrentIPOptions(ctx)
}

type ipOptionsLoad struct {
	cancel  context.CancelFunc
	done    chan struct{}
	options []IPOption
	err     error
}

type ipSelection struct {
	ctx        context.Context
	cancel     context.CancelFunc
	done       chan struct{}
	generation uint64
	operator   string
}

type IPSelector struct {
	cachedBestIP        string
	cachedBestCategory  string
	cachedSpeed         float64 // Cached download speed in MB/s
	lastCheck           time.Time
	selection           *ipSelection
	selectionGeneration uint64
	disabled            bool
	proxyActive         bool
	fixedIP             string
	operator            string
	ipOptions           []IPOption
	ipOptionsLoaded     bool
	apiLine             APILine
	ipOptionsGeneration uint64
	ipOptionsLoad       *ipOptionsLoad
	ipOptionsError      error
	ipCategories        map[string]string
	manualOnlyIPs       map[string]bool
	mu                  sync.RWMutex
}

var GlobalIPSelector = &IPSelector{}

var errManualOnlyIP = errors.New("该 IP 仅供手动选择")

// Pause both candidate loading and probes, retaining the user's choices and
// the last completed result. A canceled generation cannot repopulate either.
func (s *IPSelector) SetProxyActive(active bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if active == s.proxyActive {
		return
	}
	s.proxyActive = active
	if active {
		s.invalidateSelectionLocked()
		if load := s.ipOptionsLoad; load != nil {
			load.cancel()
			s.invalidateIPOptionsLocked()
		}
	}
}

// SetAPILine keeps existing best/fixed choices and prevents an in-progress
// selection from saving a result from the previous line.
func (s *IPSelector) SetAPILine(line APILine) {
	line = normalizeIPPoolAPILine(line)
	s.mu.Lock()
	defer s.mu.Unlock()
	if normalizeIPPoolAPILine(s.apiLine) == line {
		return
	}
	s.apiLine = line
	s.invalidateSelectionLocked()
	s.invalidateIPOptionsLocked()
}

func (s *IPSelector) invalidateIPOptionsLocked() {
	s.ipOptionsGeneration++
	s.ipOptions = nil
	s.ipOptionsLoaded = false
	s.ipCategories = nil
	s.ipOptionsLoad = nil
	s.ipOptionsError = nil
}

func (s *IPSelector) GetAPILine() APILine {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return normalizeIPPoolAPILine(s.apiLine)
}

// GetIPOptionsError reports an API failure when built-in candidates were used.
func (s *IPSelector) GetIPOptionsError() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ipOptionsError
}

// InvalidateFailedIPOptions permits a later explicit user request to retry the
// same line. Successful caches and an already running load are left alone.
func (s *IPSelector) InvalidateFailedIPOptions() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ipOptionsLoaded || s.ipOptionsError == nil || s.ipOptionsLoad != nil {
		return
	}
	s.invalidateIPOptionsLocked()
}

func (s *IPSelector) SetFixedIP(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.applySettingsLocked(!s.disabled, ip, s.operator)
}

// ApplySettings atomically applies the saved modes and invalidates stale work.
func (s *IPSelector) ApplySettings(enabled bool, fixedIP, operator string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.applySettingsLocked(enabled, fixedIP, operator)
}

func (s *IPSelector) applySettingsLocked(enabled bool, fixedIP, operator string) {
	disabled := !enabled
	if disabled == s.disabled && fixedIP == s.fixedIP && operator == s.operator {
		return
	}
	if operator != s.operator || (fixedIP == "" && fixedIP != s.fixedIP) {
		s.clearCachedBestIPLocked()
	}
	s.disabled, s.fixedIP, s.operator = disabled, fixedIP, operator
	s.invalidateSelectionLocked()
}

func (s *IPSelector) clearCachedBestIPLocked() {
	s.cachedBestIP = ""
	s.cachedBestCategory = ""
	s.cachedSpeed = 0
	s.lastCheck = time.Time{}
}

func (s *IPSelector) invalidateSelectionLocked() {
	s.selectionGeneration++
	if s.selection != nil {
		s.selection.cancel()
	}
}

func (s *IPSelector) GetFixedIP() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.fixedIP
}

func (s *IPSelector) IsSelecting() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return !s.proxyActive && !s.disabled && s.fixedIP == "" && s.selection != nil
}

func (s *IPSelector) GetCachedSpeed() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cachedSpeed
}

func (s *IPSelector) GetBestIP(_ string) string {
	for {
		s.mu.Lock()
		if s.proxyActive || s.fixedIP != "" || s.cachedBestIP != "" || s.disabled {
			ip := s.bestIPLocked()
			s.mu.Unlock()
			return ip
		}
		if s.selection == nil {
			selection := s.beginSelectionLocked(context.Background())
			s.mu.Unlock()
			option, _ := s.executeSelection(selection)
			return option.IP
		}
		current := s.selection
		s.mu.Unlock()

		timeout := time.NewTimer(30 * time.Second)
		select {
		case <-timeout.C:
			return ""
		case <-current.done:
			timeout.Stop()
		}
		s.mu.RLock()
		ip := s.bestIPLocked()
		stale := current.generation != s.selectionGeneration
		s.mu.RUnlock()
		if ip != "" || !stale {
			return ip
		}
	}
}

func (s *IPSelector) GetCachedBestIP() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.bestIPLocked()
}

func (s *IPSelector) bestIPLocked() string {
	if s.proxyActive {
		return ""
	}
	if s.fixedIP != "" {
		return s.fixedIP
	}
	return s.cachedBestIP
}

func (s *IPSelector) SetIPOptions(options []IPOption) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setIPOptionsLocked(normalizeIPOptions(options))
}

func (s *IPSelector) setIPOptionsForTest(options []IPOption) {
	s.SetIPOptions(options)
}

func (s *IPSelector) GetCachedBestIPOption() IPOption {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.proxyActive {
		return IPOption{}
	}
	if s.fixedIP != "" {
		return IPOption{IP: s.fixedIP, Category: s.categoryForIPLocked(s.fixedIP)}
	}
	if s.cachedBestIP == "" {
		return IPOption{}
	}
	category := s.cachedBestCategory
	if category == "" {
		category = s.categoryForIPLocked(s.cachedBestIP)
	}
	return IPOption{IP: s.cachedBestIP, Category: category}
}

func (s *IPSelector) getIPOptions(fetcher func() ([]IPOption, error)) []IPOption {
	options, _ := s.getIPOptionsContext(context.Background(), func(context.Context, APILine) ([]IPOption, error) {
		return fetcher()
	})
	return options
}

func (s *IPSelector) getCurrentIPOptions(ctx context.Context) ([]IPOption, error) {
	return s.getIPOptionsContext(ctx, func(ctx context.Context, line APILine) ([]IPOption, error) {
		return fetchRemoteIPOptionsForLine(ctx, steamCDNDomain, line)
	})
}

// A load belongs to the line and generation observed on entry. Switching lines
// allows a new load immediately; old callers finish without refilling its cache.
func (s *IPSelector) getIPOptionsContext(ctx context.Context, fetcher func(context.Context, APILine) ([]IPOption, error)) ([]IPOption, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.proxyActive {
		s.mu.Unlock()
		return nil, errors.New("代理模式已暂停优选 IP")
	}
	if s.ipOptionsLoaded {
		options := cloneIPOptions(s.ipOptions)
		err := s.ipOptionsError
		s.mu.Unlock()
		return options, err
	}
	if load := s.ipOptionsLoad; load != nil {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-load.done:
			return cloneIPOptions(load.options), load.err
		}
	}
	line, generation := normalizeIPPoolAPILine(s.apiLine), s.ipOptionsGeneration
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	load := &ipOptionsLoad{done: make(chan struct{}), cancel: cancel}
	s.ipOptionsLoad = load
	s.mu.Unlock()

	options, err := fetcher(ctx, line)
	options = normalizeIPOptions(options)
	if err == nil && len(options) == 0 {
		err = NewAPIRequestError(line, fmt.Errorf("IP pool returned no valid entries"))
	}

	s.mu.Lock()
	if ctx.Err() != nil {
		options, err = nil, ctx.Err()
	} else if err != nil {
		options = defaultIPOptions()
		// A failed refresh must not re-enable a known manual-only IP via the built-in pool.
		for i := range options {
			if s.manualOnlyIPs[options[i].IP] {
				options[i].Recommend = manualIPTag
			}
		}
	}
	load.options, load.err = cloneIPOptions(options), err
	if generation == s.ipOptionsGeneration && s.ipOptionsLoad == load {
		if ctx.Err() == nil {
			s.setIPOptionsLocked(options)
			s.ipOptionsError = err
		}
		s.ipOptionsLoad = nil
	}
	close(load.done)
	s.mu.Unlock()
	return cloneIPOptions(options), err
}

func (s *IPSelector) setIPOptionsLocked(options []IPOption) {
	s.ipOptions = cloneIPOptions(options)
	s.ipOptionsLoaded = len(options) > 0
	s.ipCategories = make(map[string]string, len(options))
	s.manualOnlyIPs = make(map[string]bool)
	for _, option := range options {
		s.ipCategories[option.IP] = option.Category
		if option.hasRecommendTag(manualIPTag) {
			s.manualOnlyIPs[option.IP] = true
		}
	}
	if s.manualOnlyIPs[s.cachedBestIP] {
		s.clearCachedBestIPLocked()
	} else if s.cachedBestIP != "" && s.cachedBestCategory == "" {
		s.cachedBestCategory = s.categoryForIPLocked(s.cachedBestIP)
	}
}

func (s *IPSelector) categoryForIPLocked(ip string) string {
	if category, ok := s.ipCategories[ip]; ok && category != "" {
		return category
	}
	for _, option := range defaultIPOptions() {
		if option.IP == ip {
			return option.Category
		}
	}
	return customIPCategory
}

func cloneIPOptions(options []IPOption) []IPOption {
	if options == nil {
		return []IPOption{}
	}
	next := make([]IPOption, len(options))
	copy(next, options)
	return next
}

// RetestBestIP refreshes the current line's candidates and tests them even if
// an automatic result is already cached.
func (s *IPSelector) RetestBestIP(ctx context.Context, onStart func()) (IPOption, error) {
	s.mu.Lock()
	if s.proxyActive || s.disabled || s.fixedIP != "" {
		s.mu.Unlock()
		return IPOption{}, errors.New("请开启自动优选 IP 后重试")
	}
	if s.selection != nil {
		s.mu.Unlock()
		return IPOption{}, errors.New("正在优选最佳线路，请稍候")
	}
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return IPOption{}, err
	}
	s.invalidateIPOptionsLocked()
	selection := s.beginSelectionLocked(ctx)
	s.mu.Unlock()

	if onStart != nil {
		onStart()
	}
	return s.executeSelection(selection)
}

func (s *IPSelector) beginSelectionLocked(ctx context.Context) *ipSelection {
	ctx, cancel := context.WithCancel(ctx)
	selection := &ipSelection{
		ctx: ctx, cancel: cancel, done: make(chan struct{}),
		generation: s.selectionGeneration, operator: s.operator,
	}
	s.selection = selection
	return selection
}

// A retry from the settings page can refresh the pool while probes are queued.
func (s *IPSelector) isManualOnly(ip string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.manualOnlyIPs[ip]
}

func (s *IPSelector) executeSelection(selection *ipSelection) (IPOption, error) {
	candidates, _ := s.getCurrentIPOptions(selection.ctx)
	ip, speed := selectBestIP(selection.ctx, candidates, selection.operator, s.pingIP, s.testDownloadSpeed)
	return s.finishSelection(selection, ip, speed)
}

func (s *IPSelector) finishSelection(selection *ipSelection, ip string, speed float64) (IPOption, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer selection.cancel()
	defer close(selection.done)
	s.selection = nil
	if selection.generation != s.selectionGeneration {
		return IPOption{}, errors.New("优选设置已更改，请重试")
	}
	if err := selection.ctx.Err(); err != nil {
		return IPOption{}, err
	}
	if s.manualOnlyIPs[ip] {
		return IPOption{}, errManualOnlyIP
	}
	if ip == "" {
		return IPOption{}, errors.New("所有候选节点测速均失败，请重试")
	}

	option := IPOption{IP: ip, Category: s.categoryForIPLocked(ip)}
	s.cachedBestIP = option.IP
	s.cachedBestCategory = option.Category
	s.cachedSpeed = speed
	s.lastCheck = time.Now()
	return option, nil
}

// CalculateThreadCount determines the number of parallel download workers.
// With dynamic 5MB blocks, worker count is capped by the number of blocks
// (no point spawning more workers than there are tasks).
func CalculateThreadCount(fileSize int64, maxThreads int) int {
	if maxThreads <= 0 {
		maxThreads = 8
	}

	const blockSize = 5 * 1024 * 1024
	if fileSize < blockSize {
		return 1
	}

	numBlocks := int((fileSize + blockSize - 1) / blockSize)
	return min(maxThreads, numBlocks)
}
