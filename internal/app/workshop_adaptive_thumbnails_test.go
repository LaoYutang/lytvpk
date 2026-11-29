package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"vpk-manager/internal/network"
)

func TestWorkshopListAdaptiveThumbnails(t *testing.T) {
	const normalSource = "https://images.steamusercontent.com/ugc/16518020715887013416/E1D3CA0B74EF5F35E5FE3F48AFA2FB2ADE5C5221/"
	const voiceSource = "https://images.steamusercontent.com/ugc/16235616687041577538/3067A207095C6B6E3E93C68D8C2270D6DEA34C75/"
	const gifSource = "https://images.steamusercontent.com/ugc/18103302877366585120/5D1BCA74A0217F17C21743CA242B53278868D0D9/"
	const pngSource = "https://images.steamusercontent.com/ugc/12452845469652875423/72A6FAABBC2B2BE05668696FD11D919C5CC41F45/"
	const invalidSource = "https://outside.invalid/ugc/16518020715887013416/E1D3CA0B74EF5F35E5FE3F48AFA2FB2ADE5C5221/"
	type fixture struct {
		id, source, size      string
		limited, hasThumbnail bool
	}
	pages := [][]fixture{{
		{"3847692001", normalSource, `"3157306"`, false, false},
		{"3847689726", voiceSource, `"4488267"`, false, false},
		{"31", normalSource, `"8388608"`, false, false},
		{"32", normalSource, `8388608`, false, false},
		{"33", normalSource, "", false, false},
		{"34", normalSource, `null`, false, false},
		{"35", normalSource, `"not a byte count"`, false, false},
		{"36", normalSource, `"0"`, false, false},
		{"37", normalSource, `-1`, false, false},
		{"38", normalSource, `{"bad":true}`, false, false},
		{"39", normalSource, `"18446744073709551616"`, false, false},
		{"40", normalSource, `8388608.5`, false, false},
	}, {
		{"3847712040", gifSource, `"9998241"`, true, true},
		{"3847818249", pngSource, `"26214207"`, true, true},
		{"51", normalSource, `8388609`, true, true},
		{"52", invalidSource, `"10485760"`, true, false},
	}}

	// Start one local listener to test the actual URL adapter. No media is fetched.
	proxy := network.NewImageProxyServer(network.GlobalIPSelector)
	if err := proxy.Start(); err != nil {
		t.Fatal(err)
	}
	for _, line := range []network.APILine{network.APILinePrimary, network.APILineBackup} {
		t.Run(string(line), func(t *testing.T) {
			app, operation := newAPIRequestTestOperation(t, line)
			app.proxyServer = proxy
			app.workshopPreferredIP = line == network.APILineBackup
			var calls []string
			setAPIRequestTestTransport(operation, workshopRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				page, _ := strconv.Atoi(r.URL.Query().Get("page"))
				if r.Method != http.MethodGet || page < 1 || page > len(pages) || r.URL.Query().Get("sort") != "trend" {
					t.Fatalf("changed request: %s %s", r.Method, r.URL)
				}
				calls = append(calls, r.URL.Query().Get("page"))
				entries := make([]string, 0, len(pages[page-1]))
				for _, row := range pages[page-1] {
					// Oversized MOD file_size and injected derived fields must not
					// affect a cover whose preview_file_size is missing or small.
					data := fmt.Sprintf(`{"publishedfileid":%q,"preview_url":%q,"file_size":"456789000","thumbnail_url":"https://outside.invalid","thumbnail_limited":true`, row.id, row.source)
					if row.size != "" {
						data += `,"preview_file_size":` + row.size
					}
					entries = append(entries, data+"}")
				}
				body := `{"response":{"total":50,"publishedfiledetails":[` + strings.Join(entries, ",") + "]}}"
				return workshopJSONResponse(r, body), nil
			}))
			for index, page := range pages {
				opts := WorkshopQueryOptions{Page: index + 1, Sort: "trend", FileType: "0"}
				result, err := app.fetchWorkshopListWithOperation(operation, opts)
				if err != nil || len(result.Items) != len(page) || result.Total != 50 {
					t.Fatalf("page %d returned %+v, %v", index+1, result, err)
				}
				for i, want := range page {
					item := result.Items[i]
					if item.PublishedFileId != want.id || item.ThumbnailLimited != want.limited || (item.ThumbnailURL != "") != want.hasThumbnail {
						t.Fatalf("wrong policy for %s: %+v", want.id, item)
					}
					source := want.source
					if app.workshopPreferredIP {
						source = proxy.GetProxyUrl(source)
					}
					if item.PreviewUrl != source {
						t.Fatalf("original preview changed for %s", want.id)
					}
					if want.hasThumbnail {
						u, err := url.Parse(item.ThumbnailURL)
						if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/thumbnail" ||
							u.Query().Get("url") != want.source || (u.Query().Get("preferred") == "1") != app.workshopPreferredIP {
							t.Fatalf("wrong bounded URL for %s", want.id)
						}
					} else if !want.limited {
						data, err := json.Marshal(item)
						if err != nil || strings.Contains(string(data), `"thumbnail_`) || strings.Contains(string(data), `"preview_file_size"`) {
							t.Fatalf("ordinary item shape changed: %s %v", data, err)
						}
					}
				}
				if _, err := app.fetchWorkshopListWithOperation(operation, opts); err != nil || len(calls) != index+1 {
					t.Fatal("same-page cache missed", calls, err)
				}
			}
			if strings.Join(calls, ",") != "1,2" {
				t.Fatalf("changed paging requests: %v", calls)
			}
		})
	}
}
