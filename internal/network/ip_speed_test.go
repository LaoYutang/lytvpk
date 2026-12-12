package network

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSpeedTestCandidatesUseRecommendationsAndOrdinaryRank(t *testing.T) {
	options := []IPOption{
		{IP: "203.0.113.1", Recommend: "移动, 联通"},
		{IP: "203.0.113.2", Recommend: "移动"},
		{IP: "203.0.113.3", Recommend: "电信"},
		{IP: "203.0.113.4"},
		{IP: "203.0.113.5"},
		{IP: "203.0.113.6", Recommend: "移动"},
		{IP: "203.0.113.7"},
		{IP: "203.0.113.8", Recommend: "移动"},
		{IP: "203.0.113.1"},
	}
	tests := []struct {
		name       string
		operator   string
		noMetadata bool
		wantPing   string
		wantSpeed  string
		wantBest   string
	}{
		{name: "all recommendations plus three ordinary nodes", operator: "移动", wantPing: "3457", wantSpeed: "1234568", wantBest: "8"},
		{name: "matches second tag", operator: "联通", wantPing: "2345678", wantSpeed: "1234", wantBest: "4"},
		{name: "no operator", wantPing: "12345678", wantSpeed: "12345", wantBest: "5"},
		{name: "no matching recommendation", operator: "其他", wantPing: "12345678", wantSpeed: "12345", wantBest: "5"},
		{name: "relay without metadata", operator: "移动", noMetadata: true, wantPing: "12345678", wantSpeed: "12345", wantBest: "5"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidates := slices.Clone(options)
			if test.noMetadata {
				for index := range candidates {
					candidates[index].Recommend = ""
				}
			}
			var mu sync.Mutex
			var pinged, downloaded []byte
			ping := func(_ context.Context, ip string) (time.Duration, error) {
				last := ip[len(ip)-1]
				mu.Lock()
				pinged = append(pinged, last)
				mu.Unlock()
				return time.Duration(last-'0') * time.Millisecond, nil
			}
			speed := func(_ context.Context, ip string) (float64, error) {
				last := ip[len(ip)-1]
				mu.Lock()
				downloaded = append(downloaded, last)
				mu.Unlock()
				if last == '1' {
					return 100, errors.New("download failed")
				}
				return float64(last - '0'), nil
			}
			best, bestSpeed := selectBestIP(context.Background(), candidates, test.operator, ping, speed)
			slices.Sort(pinged)
			slices.Sort(downloaded)
			if string(pinged) != test.wantPing || string(downloaded) != test.wantSpeed || best != "203.0.113."+test.wantBest || bestSpeed != float64(test.wantBest[0]-'0') {
				t.Fatalf("pinged=%q downloaded=%q best=%q speed=%v", pinged, downloaded, best, bestSpeed)
			}
		})
	}
}

func TestManualTagExcludedBeforeLatencyAndDownload(t *testing.T) {
	options := []IPOption{
		{IP: "192.0.2.1", Recommend: "手动"},
		{IP: "192.0.2.2", Recommend: "手动,移动"},
		{IP: "192.0.2.3", Recommend: "移动"},
		{IP: "::ffff:192.0.2.3", Recommend: "联通, 手动 "},
		{IP: "192.0.2.4", Recommend: "非手动,手动线路"},
	}
	for _, operator := range []string{"", "移动"} {
		ping := func(_ context.Context, ip string) (time.Duration, error) {
			if ip != "192.0.2.4" {
				t.Errorf("manual IP reached latency check: %s", ip)
			}
			return time.Millisecond, nil
		}
		download := func(_ context.Context, ip string) (float64, error) {
			if ip != "192.0.2.4" {
				t.Errorf("manual IP reached download: %s", ip)
			}
			return 5, nil
		}
		best, speed := selectBestIP(t.Context(), options, operator, ping, download)
		if best != "192.0.2.4" || speed != 5 {
			t.Fatalf("operator %q: best=%q speed=%v", operator, best, speed)
		}
		best, speed = selectBestIP(t.Context(), options, operator, ping, func(_ context.Context, ip string) (float64, error) {
			if ip != "192.0.2.4" {
				t.Errorf("manual IP used as fallback: %s", ip)
			}
			return 0, errors.New("offline")
		})
		if best != "" || speed != 0 {
			t.Fatalf("unexpected fallback: ip=%q speed=%v", best, speed)
		}
	}
}

func TestSpeedWorkersFillFreeSlotAndStartIndependentTimeouts(t *testing.T) {
	type start struct {
		ip       string
		deadline time.Time
	}
	started := make(chan start, 4)
	finish := map[string]chan struct{}{
		"1": make(chan struct{}),
		"2": make(chan struct{}),
		"3": make(chan struct{}),
		"4": make(chan struct{}),
	}
	ctx, timeoutCancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer timeoutCancel()
	download := func(ctx context.Context, ip string) (float64, error) {
		deadline, _ := ctx.Deadline()
		started <- start{ip, deadline}
		select {
		case <-finish[ip]:
			return float64(ip[0] - '0'), nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	var run sync.WaitGroup
	var best string
	run.Go(func() {
		best, _ = fastestByDownload(ctx, []string{"1", "2", "3", "4"}, download)
	})
	defer func() {
		timeoutCancel()
		run.Wait()
	}()
	receiveStart := func() start {
		t.Helper()
		select {
		case result := <-started:
			return result
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for a download worker")
			return start{}
		}
	}
	first := make(map[string]time.Time)
	for range 3 {
		result := receiveStart()
		first[result.ip] = result.deadline
	}
	if len(first) != 3 || first["1"].IsZero() || first["2"].IsZero() || first["3"].IsZero() {
		t.Fatalf("first three jobs were not started together: %v", first)
	}
	select {
	case fourth := <-started:
		t.Fatalf("fourth download started while all slots were busy: %+v", fourth)
	default:
	}
	time.Sleep(15 * time.Millisecond)
	close(finish["1"])
	next := receiveStart()
	if next.ip != "4" || !next.deadline.After(first["1"]) || next.deadline.Sub(time.Now()) < ipSpeedTimeout-time.Second {
		t.Fatalf("next job did not get its own timeout when the first slot opened: %+v", next)
	}
	close(finish["2"])
	close(finish["3"])
	close(finish["4"])
	run.Wait()
	if best != "4" {
		t.Fatalf("fastest IP = %q, want 4", best)
	}
}

type countedIPResponse struct {
	reader io.Reader
	bytes  int
	closed bool
}

func (b *countedIPResponse) Read(p []byte) (int, error) {
	count, err := b.reader.Read(p)
	b.bytes += count
	return count, err
}

func (b *countedIPResponse) Close() error {
	b.closed = true
	return nil
}

func TestSpeedTestCapsWarmupAndSampleWhenRangeIsIgnored(t *testing.T) {
	payload := strings.Repeat("a", 2*1024*1024)
	var ranges []string
	var bodies []*countedIPResponse
	client := &http.Client{Transport: ipPoolRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		ranges = append(ranges, request.Header.Get("Range"))
		body := &countedIPResponse{reader: strings.NewReader(payload)}
		bodies = append(bodies, body)
		return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
	})}
	speed, err := measureIPDownload(context.Background(), client, "https://example.test/ugc/test")
	wantRanges := []string{"bytes=0-65535", "bytes=65536-589823"}
	if err != nil || speed <= 0 || !slices.Equal(ranges, wantRanges) {
		t.Fatalf("unexpected benchmark result: speed=%v ranges=%v err=%v", speed, ranges, err)
	}
	for index, size := range []int{ipWarmupSize, ipSampleSize} {
		if body := bodies[index]; body.bytes != size || !body.closed {
			t.Errorf("body %d: read %d bytes, want %d, closed=%v", index, body.bytes, size, body.closed)
		}
	}
}
