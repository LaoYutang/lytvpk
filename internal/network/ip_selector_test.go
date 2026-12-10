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

func TestRetestRefreshesCurrentLineAndReservesSelectionBeforeCallback(t *testing.T) {
	selector := &IPSelector{}
	selector.ApplySettings(true, "", "联通")
	selector.SetAPILine(APILineBackup)
	selector.SetIPOptions([]IPOption{{IP: "203.0.113.1", Category: "上次成功"}})
	selector.mu.Lock()
	previous := selector.beginSelectionLocked(context.Background())
	selector.mu.Unlock()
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
	start := func() *ipSelection {
		selector.mu.Lock()
		defer selector.mu.Unlock()
		return selector.beginSelectionLocked(context.Background())
	}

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
