package network

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	steamCDNSpeedTestURL = "https://cdn.steamusercontent.com/ugc/1852675168601248369/F20C8BCDE3535FB6415810D1B0A3BD7B404E4346/"
	ipSpeedWorkers       = 3
	ipSpeedTimeout       = 20 * time.Second
	ipWarmupSize         = 64 * 1024
	ipSampleSize         = 512 * 1024
)

func recommendedForOperator(recommend, operator string) bool {
	if operator == "" {
		return false
	}
	for _, name := range strings.Split(recommend, ",") {
		if strings.TrimSpace(name) == operator {
			return true
		}
	}
	return false
}

func selectBestIP(ctx context.Context, options []IPOption, operator string, ping func(context.Context, string) (time.Duration, error), download func(context.Context, string) (float64, error)) (string, float64) {
	var recommended, ordinary []string
	for _, option := range normalizeIPOptions(options) {
		if recommendedForOperator(option.Recommend, operator) {
			recommended = append(recommended, option.IP)
		} else {
			ordinary = append(ordinary, option.IP)
		}
	}
	rankCount := 5
	if len(recommended) > 0 {
		rankCount = 3
	}
	candidates := append(recommended, fastestByLatency(ctx, ordinary, rankCount, ping)...)
	return fastestByDownload(ctx, candidates, download)
}

func fastestByLatency(ctx context.Context, ips []string, limit int, ping func(context.Context, string) (time.Duration, error)) []string {
	type pingResult struct {
		ip      string
		latency time.Duration
		err     error
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	results := make([]pingResult, len(ips))
	var checks sync.WaitGroup
	for index, ip := range ips {
		checks.Go(func() {
			latency, err := ping(ctx, ip)
			results[index] = pingResult{ip: ip, latency: latency, err: err}
		})
	}
	checks.Wait()
	sort.SliceStable(results, func(i, j int) bool {
		return results[i].latency < results[j].latency
	})
	ranked := make([]string, 0, min(limit, len(results)))
	for _, result := range results {
		if result.err == nil {
			ranked = append(ranked, result.ip)
			if len(ranked) == limit {
				break
			}
		}
	}
	return ranked
}

func pingIP(ctx context.Context, ip string) (time.Duration, error) {
	start := time.Now()
	dialer := net.Dialer{Timeout: 1500 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip, "80"))
	if err != nil {
		return 0, err
	}
	latency := time.Since(start)
	conn.Close()
	return latency, nil
}

func fastestByDownload(ctx context.Context, ips []string, download func(context.Context, string) (float64, error)) (string, float64) {
	jobs := make(chan int, len(ips))
	for index := range ips {
		jobs <- index
	}
	close(jobs)
	speeds := make([]float64, len(ips))
	var workers sync.WaitGroup
	for range min(ipSpeedWorkers, len(ips)) {
		workers.Go(func() {
			for index := range jobs {
				if ctx.Err() != nil {
					return
				}
				nodeCtx, cancel := context.WithTimeout(ctx, ipSpeedTimeout)
				speed, err := download(nodeCtx, ips[index])
				if err == nil && nodeCtx.Err() == nil {
					speeds[index] = speed
				}
				cancel()
			}
		})
	}
	workers.Wait()

	var bestIP string
	var bestSpeed float64
	for index, speed := range speeds {
		if speed > bestSpeed {
			bestIP, bestSpeed = ips[index], speed
		}
	}
	return bestIP, bestSpeed
}

func testDownloadSpeed(ctx context.Context, ip, downloadURL string) (float64, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip, port))
		},
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		DisableCompression:    true,
	}
	defer transport.CloseIdleConnections()
	return measureIPDownload(ctx, &http.Client{Transport: transport}, downloadURL)
}

func measureIPDownload(ctx context.Context, client *http.Client, downloadURL string) (float64, error) {
	if _, _, err := readIPSample(ctx, client, downloadURL, 0, ipWarmupSize); err != nil {
		return 0, err
	}
	written, duration, err := readIPSample(ctx, client, downloadURL, ipWarmupSize, ipSampleSize)
	if err != nil {
		return 0, err
	}
	if written == 0 {
		return 0, errors.New("speed test returned no sample")
	}
	return float64(written) / (1024 * 1024) / max(duration, time.Nanosecond).Seconds(), nil
}

func readIPSample(ctx context.Context, client *http.Client, downloadURL string, offset, size int64) (int64, time.Duration, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return 0, 0, err
	}
	request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+size-1))
	request.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	response, err := client.Do(request)
	if err != nil {
		return 0, 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent {
		return 0, 0, fmt.Errorf("bad status: %d", response.StatusCode)
	}
	start := time.Now()
	written, err := io.Copy(io.Discard, io.LimitReader(response.Body, size))
	return written, time.Since(start), err
}
