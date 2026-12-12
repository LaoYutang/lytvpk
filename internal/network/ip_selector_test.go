package network

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDecodeIPOptionsNormalizesEntries(t *testing.T) {
	options, err := decodeIPOptions(strings.NewReader(`[
		{"ip":"23.59.72.59","category":"steam官方-韩国","recommend":"移动,联通"},
		{"ip":"23.55.51.221","category":""},
		{"ip":"not-an-ip","category":"坏数据"},
		{"ip":"::ffff:23.59.72.59","category":"重复分类","recommend":"电信"}
	]`))
	if err != nil {
		t.Fatalf("decodeIPOptions returned error: %v", err)
	}

	want := []IPOption{
		{IP: "23.59.72.59", Category: "steam官方-韩国", Recommend: "移动,联通,电信"},
		{IP: "23.55.51.221", Category: uncategorizedIPCategory},
	}
	if len(options) != len(want) {
		t.Fatalf("expected %d options, got %d: %#v", len(want), len(options), options)
	}
	for i := range want {
		if options[i] != want[i] {
			t.Fatalf("option %d: expected %#v, got %#v", i, want[i], options[i])
		}
	}
}

func TestGetBestIPOptionIncludesSelectedCategory(t *testing.T) {
	selector := &IPSelector{}
	selector.setIPOptionsForTest([]IPOption{
		{IP: "23.59.72.59", Category: "steam官方-韩国"},
	})
	selector.mu.Lock()
	selector.cachedBestIP = "23.59.72.59"
	selector.cachedSpeed = 7.5
	selector.mu.Unlock()

	option := selector.GetCachedBestIPOption()
	if option.IP != "23.59.72.59" || option.Category != "steam官方-韩国" {
		t.Fatalf("expected cached option with category, got %#v", option)
	}
}

func TestFixedIPOptionUsesKnownOrCustomCategory(t *testing.T) {
	selector := &IPSelector{}
	selector.setIPOptionsForTest([]IPOption{
		{IP: "23.55.51.221", Category: "steam官方-日本"},
	})

	selector.SetFixedIP("23.55.51.221")
	option := selector.GetCachedBestIPOption()
	if option.IP != "23.55.51.221" || option.Category != "steam官方-日本" {
		t.Fatalf("expected known fixed option, got %#v", option)
	}

	selector.SetFixedIP("203.0.113.10")
	option = selector.GetCachedBestIPOption()
	if option.IP != "203.0.113.10" || option.Category != customIPCategory {
		t.Fatalf("expected custom fixed option, got %#v", option)
	}
}

func TestDefaultIPOptionsUseBuiltinCategory(t *testing.T) {
	options := defaultIPOptions()
	if len(options) != len(defaultSteamCDNIPs) {
		t.Fatalf("expected %d default options, got %d", len(defaultSteamCDNIPs), len(options))
	}
	for _, option := range options {
		if option.IP == "" || option.Category != builtinIPCategory {
			t.Fatalf("expected builtin option, got %#v", option)
		}
	}
}

func TestGetIPOptionsUsesProcessCache(t *testing.T) {
	selector := &IPSelector{}
	fetchCount := 0
	fetcher := func() ([]IPOption, error) {
		fetchCount++
		return []IPOption{
			{IP: "23.59.72.59", Category: "steam官方-韩国"},
		}, nil
	}

	first := selector.getIPOptions(fetcher)
	first[0].Category = "被外部修改"
	second := selector.getIPOptions(fetcher)

	if fetchCount != 1 {
		t.Fatalf("expected fetcher to be called once, got %d", fetchCount)
	}
	if len(second) != 1 || second[0].Category != "steam官方-韩国" {
		t.Fatalf("expected cached copy to remain intact, got %#v", second)
	}
}

func beginTestIPSelection(t *testing.T, selector *IPSelector) *ipSelection {
	t.Helper()
	selector.mu.Lock()
	defer selector.mu.Unlock()
	return selector.beginSelectionLocked(t.Context())
}

func TestRetestManualOnlyPoolClearsAutomaticResultAndKeepsFixedChoice(t *testing.T) {
	const ip = "127.0.0.42"
	selector := &IPSelector{}
	selector.ApplySettings(true, "", "移动")
	selector.SetIPOptions([]IPOption{{IP: ip, Category: "原线路"}})
	previous := beginTestIPSelection(t, selector)
	if _, err := selector.finishSelection(previous, ip, 7); err != nil {
		t.Fatal(err)
	}

	// Load the refreshed pool inside the retest callback, before any network I/O.
	best, err := selector.RetestBestIP(t.Context(), func() {
		selector.getIPOptions(func() ([]IPOption, error) {
			return decodeIPOptions(strings.NewReader(`[
				{"ip":"127.0.0.42","category":"保留线路","recommend":"移动"},
				{"ip":"::ffff:127.0.0.42","recommend":" 手动 "}
			]`))
		})
	})
	if err == nil || best.IP != "" || selector.GetIPOptionsError() != nil || selector.IsSelecting() {
		t.Fatalf("all-manual pool: best=%+v err=%v pool error=%v", best, err, selector.GetIPOptionsError())
	}
	if selector.GetCachedBestIP() != "" || selector.GetCachedBestIPOption() != (IPOption{}) ||
		selector.cachedBestCategory != "" || selector.GetCachedSpeed() != 0 || !selector.lastCheck.IsZero() {
		t.Fatal("manual-only result survived in the automatic cache")
	}
	if got := selector.GetBestIP("unused"); got != "" {
		t.Fatalf("automatic selection fell back to %q", got)
	}

	options := selector.getIPOptions(func() ([]IPOption, error) {
		t.Fatal("valid manual pool was not cached")
		return nil, nil
	})
	if len(options) != 1 || options[0].IP != ip || options[0].Recommend != "移动,手动" {
		t.Fatalf("manual option missing after refresh: %+v", options)
	}
	selector.SetFixedIP(ip)
	selector.SetIPOptions(options)
	if selector.GetBestIP("unused") != ip || selector.GetCachedBestIPOption().Category != "保留线路" {
		t.Fatal("manual tag interfered with fixed selection")
	}
}

func TestManualRefreshRejectsInFlightWinner(t *testing.T) {
	const ip = "127.0.0.42"
	selector := &IPSelector{}
	selector.SetIPOptions([]IPOption{{IP: ip}})
	selection := beginTestIPSelection(t, selector)
	selector.SetIPOptions([]IPOption{{IP: ip, Recommend: "移动,手动"}})
	if _, err := selector.pingIP(selection.ctx, ip); !errors.Is(err, errManualOnlyIP) {
		t.Fatalf("queued latency check ignored refresh: %v", err)
	}
	if _, err := selector.testDownloadSpeed(selection.ctx, ip); !errors.Is(err, errManualOnlyIP) {
		t.Fatalf("queued download ignored refresh: %v", err)
	}
	if _, err := selector.finishSelection(selection, ip, 9); !errors.Is(err, errManualOnlyIP) || selector.GetCachedBestIP() != "" {
		t.Fatal("stale winner restored a manual-only address")
	}
	selector.SetIPOptions([]IPOption{{IP: ip, Recommend: "移动"}})
	selection = beginTestIPSelection(t, selector)
	if _, err := selector.finishSelection(selection, ip, 9); err != nil || selector.GetCachedBestIP() != ip {
		t.Fatal("removing the manual tag did not restore eligibility")
	}
}

func TestBuiltinFallbackKeepsKnownManualTag(t *testing.T) {
	selector := &IPSelector{}
	ip := defaultSteamCDNIPs[0]
	selector.SetIPOptions([]IPOption{{IP: ip, Recommend: "手动,电信"}})
	selector.SetAPILine(APILineBackup)
	options := selector.getIPOptions(func() ([]IPOption, error) {
		return nil, errors.New("offline")
	})
	if len(options) != len(defaultSteamCDNIPs) || options[0].IP != ip || !options[0].hasRecommendTag("手动") {
		t.Fatalf("fallback lost manual restriction or hid the entry: %+v", options)
	}
	if options[1].hasRecommendTag("手动") {
		t.Fatal("unrelated built-in IP was excluded")
	}
}

func TestRetestRefreshesCurrentLineAndReservesSelectionBeforeCallback(t *testing.T) {
	selector := &IPSelector{}
	selector.ApplySettings(true, "", "联通")
	selector.SetAPILine(APILineBackup)
	selector.SetIPOptions([]IPOption{{IP: "203.0.113.1", Category: "上次成功"}})
	previous := beginTestIPSelection(t, selector)
	best, err := selector.finishSelection(previous, "203.0.113.1", 7)
	if err != nil {
		t.Fatal(err)
	}
	generation := selector.ipOptionsGeneration
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err = selector.RetestBestIP(ctx, func() {
		defer cancel()
		if !selector.IsSelecting() || selector.ipOptionsLoaded || selector.ipOptionsGeneration != generation+1 || selector.GetAPILine() != APILineBackup {
			t.Error("manual retest did not reserve the selection and refresh the current line")
		}
		if _, duplicateErr := selector.RetestBestIP(ctx, func() { t.Error("duplicate retest started") }); duplicateErr == nil {
			t.Error("concurrent retest was accepted")
		}
	})
	if !errors.Is(err, context.Canceled) || selector.IsSelecting() || selector.GetCachedBestIPOption() != best || selector.GetCachedSpeed() != 7 {
		t.Fatalf("retest did not preserve the previous record after cancellation: option=%+v speed=%v err=%v", selector.GetCachedBestIPOption(), selector.GetCachedSpeed(), err)
	}
}

func TestSelectionOnlyUpdatesSuccessfulCurrentSettings(t *testing.T) {
	selector := &IPSelector{}
	selector.ApplySettings(true, "", "电信")
	selector.SetIPOptions([]IPOption{{IP: "203.0.113.1", Category: "上次成功"}})
	start := func() *ipSelection { return beginTestIPSelection(t, selector) }

	best, err := selector.finishSelection(start(), "203.0.113.1", 7)
	if err != nil {
		t.Fatal(err)
	}
	failed := start()
	selector.SetIPOptions([]IPOption{{IP: "203.0.113.2", Category: "候选"}})
	if _, err := selector.finishSelection(failed, "", 0); err == nil || selector.GetCachedBestIPOption() != best || selector.GetCachedSpeed() != 7 {
		t.Fatalf("failed retest overwrote the previous result: option=%+v speed=%v err=%v", selector.GetCachedBestIPOption(), selector.GetCachedSpeed(), err)
	}

	stale := start()
	selector.ApplySettings(true, "", "移动")
	selector.ApplySettings(true, "", "电信")
	if stale.ctx.Err() == nil {
		t.Fatal("operator changes did not cancel the old selection")
	}
	if _, err := selector.finishSelection(stale, "203.0.113.2", 9); err == nil || selector.GetCachedBestIP() != "" || selector.GetCachedSpeed() != 0 {
		t.Fatalf("stale selection replaced the result after an operator change: ip=%q err=%v", selector.GetCachedBestIP(), err)
	}

	selector.ApplySettings(true, "203.0.113.3", "移动")
	if got := selector.GetBestIP("unused"); got != "203.0.113.3" {
		t.Fatalf("configured fixed address changed: %q", got)
	}
	if _, err := selector.RetestBestIP(context.Background(), nil); err == nil {
		t.Fatal("retest was allowed in fixed mode")
	}
	selector.ApplySettings(false, "", "移动")
	if _, err := selector.RetestBestIP(context.Background(), nil); err == nil {
		t.Fatal("retest was allowed while disabled")
	}
}
