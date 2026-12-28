package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestWorkshopTranslateProviderSaveLoadAndValidation(t *testing.T) {
	app := newConfigTestApp(t)

	if got := app.GetWorkshopTranslateProvider(); got != workshopTranslateProviderMicrosoft {
		t.Fatalf("expected default provider %q, got %q", workshopTranslateProviderMicrosoft, got)
	}
	if err := app.SetWorkshopTranslateProvider(workshopTranslateProviderYandex); err != nil {
		t.Fatalf("set provider: %v", err)
	}
	if got := app.GetWorkshopTranslateProvider(); got != workshopTranslateProviderYandex {
		t.Fatalf("expected provider %q, got %q", workshopTranslateProviderYandex, got)
	}
	if err := app.SetWorkshopTranslateProvider("invalid"); err == nil {
		t.Fatalf("expected invalid provider to be rejected")
	}
	if got := app.GetWorkshopTranslateProvider(); got != workshopTranslateProviderYandex {
		t.Fatalf("expected invalid provider not to change state, got %q", got)
	}

	reloaded := newConfigTestApp(t)
	reloaded.configDir = app.configDir
	reloaded.configPath = app.configPath
	reloaded.serversPath = app.serversPath
	reloaded.workshopWatchLaterPath = app.workshopWatchLaterPath
	reloaded.loadConfig()
	if got := reloaded.GetWorkshopTranslateProvider(); got != workshopTranslateProviderYandex {
		t.Fatalf("expected loaded provider %q, got %q", workshopTranslateProviderYandex, got)
	}
}

func TestTranslateWorkshopDescriptionWithYandex(t *testing.T) {
	originalBaseURL := yandexTranslateBaseURL
	originalClient := workshopTranslateClient
	defer func() {
		yandexTranslateBaseURL = originalBaseURL
		workshopTranslateClient = originalClient
	}()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "ru.yandex.translate/3.20.2024" {
			t.Fatalf("unexpected user agent: %q", got)
		}
		if r.URL.Path == "/api/v1/tr.json/detect" {
			if r.URL.Query().Get("srv") != "android" || r.URL.Query().Get("id") == "" || r.URL.Query().Get("text") != "hello" {
				t.Fatalf("unexpected detect query: %s", r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"code":200,"lang":"en"}`))
			return
		}
		if r.URL.Path != "/api/v1/tr.json/translate" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("srv") != "android" || r.URL.Query().Get("format") != "text" || r.URL.Query().Get("ucid") == "" {
			t.Fatalf("unexpected query: %s", r.URL.RawQuery)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("parse form: %v", err)
		}
		if got := r.FormValue("text"); got != "hello" {
			t.Fatalf("unexpected text: %q", got)
		}
		if got := r.FormValue("lang"); got != "en-zh" {
			t.Fatalf("unexpected lang: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"code":200,"lang":"en-zh","text":["你好"]}`))
	}))
	defer server.Close()

	yandexTranslateBaseURL = server.URL + "/api/v1/tr.json"
	workshopTranslateClient = server.Client()

	app := newConfigTestApp(t)
	if err := app.SetWorkshopTranslateProvider(workshopTranslateProviderYandex); err != nil {
		t.Fatalf("set provider: %v", err)
	}
	result, err := app.TranslateWorkshopDescription("hello")
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if result.Provider != workshopTranslateProviderYandex || result.Text != "你好" {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestTranslateWorkshopDescriptionWithYandexChineseSource(t *testing.T) {
	originalBaseURL := yandexTranslateBaseURL
	originalClient := workshopTranslateClient
	defer func() {
		yandexTranslateBaseURL = originalBaseURL
		workshopTranslateClient = originalClient
	}()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/tr.json/detect" {
			t.Fatalf("expected detect only, got path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"code":200,"lang":"zh"}`))
	}))
	defer server.Close()

	yandexTranslateBaseURL = server.URL + "/api/v1/tr.json"
	workshopTranslateClient = server.Client()

	app := newConfigTestApp(t)
	if err := app.SetWorkshopTranslateProvider(workshopTranslateProviderYandex); err != nil {
		t.Fatalf("set provider: %v", err)
	}
	result, err := app.TranslateWorkshopDescription("你好")
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if result.Provider != workshopTranslateProviderYandex || result.Text != "你好" {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestTranslateWorkshopDescriptionWithMicrosoftSignature(t *testing.T) {
	originalBaseURL := microsoftTranslateBaseURL
	originalClient := workshopTranslateClient
	defer func() {
		microsoftTranslateBaseURL = originalBaseURL
		workshopTranslateClient = originalClient
	}()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/translate" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("api-version") != "3.0" || r.URL.Query().Get("to") != "zh-Hans" {
			t.Fatalf("unexpected query: %s", r.URL.RawQuery)
		}
		if signature := r.Header.Get("X-MT-Signature"); !strings.HasPrefix(signature, "MSTranslatorAndroidApp::") {
			t.Fatalf("missing microsoft signature: %q", signature)
		}

		var body []map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if len(body) != 1 || body[0]["Text"] != "hello" {
			t.Fatalf("unexpected body: %#v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[{"translations":[{"text":"你好","to":"zh-Hans"}]}]`))
	}))
	defer server.Close()

	microsoftTranslateBaseURL = server.URL
	workshopTranslateClient = server.Client()

	app := newConfigTestApp(t)
	result, err := app.TranslateWorkshopDescription("hello")
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if result.Provider != workshopTranslateProviderMicrosoft || result.Text != "你好" {
		t.Fatalf("unexpected result: %#v", result)
	}
}

// 只替换传输层，走与 Wails 相同的入口、编码和响应处理。
func mockMicrosoftTranslation(t *testing.T, reply func(*http.Request, string) (*http.Response, error)) {
	t.Helper()
	mockMicrosoftTranslationBatch(t, func(req *http.Request, texts []string) (*http.Response, error) {
		if len(texts) != 1 {
			t.Fatalf("expected a single text, got %d", len(texts))
		}
		return reply(req, texts[0])
	})
}

func mockMicrosoftTranslationBatch(t *testing.T, reply func(*http.Request, []string) (*http.Response, error)) {
	t.Helper()
	original := workshopTranslateClient
	t.Cleanup(func() { workshopTranslateClient = original })
	client := *original
	client.Transport = workshopRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body []map[string]string
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || len(body) == 0 {
			t.Fatalf("invalid translation payload: %v", err)
		}
		texts := make([]string, len(body))
		units := 0
		for i, item := range body {
			texts[i] = item["Text"]
			units += microsoftTextUnits(texts[i])
			if len(item) != 1 || texts[i] == "" || units > 800 {
				t.Fatalf("invalid translation item %d, total units=%d", i, units)
			}
		}
		return reply(req, texts)
	})
	workshopTranslateClient = &client
}

func TestMicrosoftTranslationBatchPreservesPositions(t *testing.T) {
	input := []string{"same", "  \n🤖", strings.Repeat("中", 787), "same"} // 800 UTF-16 码元
	calls := 0
	mockMicrosoftTranslationBatch(t, func(r *http.Request, texts []string) (*http.Response, error) {
		calls++
		if !slices.Equal(texts, input) {
			t.Fatalf("batch changed: %q", texts)
		}
		return workshopJSONResponse(r, `[
			{"translations":[{"text":"第一项"}]},
			{"translations":[]},
			{"translations":[{"text":"  "}]},
			{"translations":[{"text":"第四项"}]}
		]`), nil
	})
	got, err := (&App{}).TranslateWorkshopDescriptionBatch(input)
	if err != nil || calls != 1 || !slices.Equal(got, []string{"第一项", "", "", "第四项"}) {
		t.Fatalf("calls=%d result=%q err=%v", calls, got, err)
	}
}

func TestMicrosoftTranslationBatchRejectsBeforeRequest(t *testing.T) {
	mockMicrosoftTranslationBatch(t, func(*http.Request, []string) (*http.Response, error) {
		t.Fatal("invalid batch sent a request")
		return nil, nil
	})
	for _, tc := range []struct {
		provider string
		input    []string
	}{
		{"", nil},
		{"", []string{"ok", ""}},
		{"", []string{"ok", " \r\n "}},
		{"", []string{strings.Repeat("a", 799), "🤖"}},
		{"", []string{strings.Repeat("中", 801)}},
		{"yandex", []string{"test"}},
		{"custom", []string{"test"}},
	} {
		a := &App{workshopTranslateProvider: tc.provider}
		if got, err := a.TranslateWorkshopDescriptionBatch(tc.input); err == nil || got != nil {
			t.Fatalf("invalid batch accepted: provider=%s result=%q err=%v", tc.provider, got, err)
		}
	}
}

func TestMicrosoftTranslationBatchRequiresExactCount(t *testing.T) {
	for _, payload := range []string{`[]`, `[{"translations":[{"text":"错位"}]}]`, `[{},{},{}]`} {
		t.Run(payload, func(t *testing.T) {
			mockMicrosoftTranslationBatch(t, func(r *http.Request, _ []string) (*http.Response, error) {
				return workshopJSONResponse(r, payload), nil
			})
			if got, err := (&App{}).TranslateWorkshopDescriptionBatch([]string{"a", "b"}); err == nil || got != nil {
				t.Fatalf("unexpected mapping: %q err=%v", got, err)
			}
		})
	}
}

func TestMicrosoftTranslationBatchSharesCooldown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &App{}
		calls := 0
		mockMicrosoftTranslationBatch(t, func(r *http.Request, _ []string) (*http.Response, error) {
			calls++
			resp := workshopJSONResponse(r, `{"error":{"code":429001}}`)
			resp.StatusCode = http.StatusTooManyRequests
			resp.Header.Set("Retry-After", "2")
			return resp, nil
		})
		input := []string{"first", "second"}
		if got, err := a.TranslateWorkshopDescriptionBatch(input); err == nil || got != nil || !strings.Contains(err.Error(), "429001") {
			t.Fatalf("batch limit result=%v err=%v", got, err)
		}
		if _, err := a.TranslateWorkshopDescription("single"); err == nil || calls != 1 {
			t.Fatalf("batch did not stop single request: calls=%d err=%v", calls, err)
		}
		time.Sleep(2 * time.Second)
		if _, err := a.TranslateWorkshopDescription("single"); err == nil || calls != 2 {
			t.Fatalf("expected second 429: calls=%d err=%v", calls, err)
		}
		if _, err := a.TranslateWorkshopDescriptionBatch(input); err == nil || calls != 2 {
			t.Fatalf("single did not stop batch request: calls=%d err=%v", calls, err)
		}
	})
}

func TestMicrosoftTranslationBoundaries(t *testing.T) {
	var sizes []int
	mockMicrosoftTranslation(t, func(r *http.Request, text string) (*http.Response, error) {
		sizes = append(sizes, microsoftTextUnits(text))
		body, _ := json.Marshal([]map[string]any{{"translations": []map[string]string{{"text": text}}}})
		return workshopJSONResponse(r, string(body)), nil
	})
	for _, tc := range []struct {
		input string
		want  []int
	}{
		{strings.Repeat("a", 799), []int{799}},
		{strings.Repeat("a", 800), []int{800}},
		{strings.Repeat("a", 801), []int{800, 1}},
		{strings.Repeat("中", 800), []int{800}},
		{strings.Repeat("中", 801), []int{800, 1}},
		{strings.Repeat("🤖", 400), []int{800}},
		{strings.Repeat("🤖", 400) + "a", []int{800, 1}},
		{strings.Repeat("a", 799) + "🤖", []int{799, 2}},
		{strings.Repeat("a", 1006), []int{800, 206}},
		{strings.Repeat("a", 4001), []int{800, 800, 800, 800, 800, 1}},
		{strings.Repeat("a", 5001), []int{800, 800, 800, 800, 800, 800, 201}},
	} {
		sizes = nil
		got, err := (&App{}).TranslateWorkshopDescription(tc.input)
		if err != nil || got.Text != tc.input || !slices.Equal(sizes, tc.want) {
			t.Fatalf("size=%d calls=%v err=%v", microsoftTextUnits(tc.input), sizes, err)
		}
	}
}

func TestMicrosoftTranslationIndivisibleRejection(t *testing.T) {
	mockMicrosoftTranslation(t, func(r *http.Request, text string) (*http.Response, error) {
		resp := workshopJSONResponse(r, `{"error":{"code":400050}}`)
		resp.StatusCode = http.StatusBadRequest
		return resp, nil
	})
	got, err := (&App{}).TranslateWorkshopDescription("𠮷")
	if err == nil || got.Text != "" || !strings.Contains(err.Error(), "400050") {
		t.Fatalf("result=%q err=%v", got.Text, err)
	}
}

func TestMicrosoftTranslationJoinsInOrder(t *testing.T) {
	a, b := strings.Repeat("a", 799), strings.Repeat("图", 500)
	var calls []string
	mockMicrosoftTranslation(t, func(r *http.Request, text string) (*http.Response, error) {
		calls = append(calls, text)
		if text == a {
			return workshopJSONResponse(r, `[{"translations":[{"text":"第一句"}]}]`), nil
		}
		return workshopJSONResponse(r, `[{"translations":[{"text":"第二句"}]}]`), nil
	})
	got, err := newConfigTestApp(t).TranslateWorkshopDescription(a + "\r\n \t" + b)
	if err != nil || got.Text != "第一句\r\n \t第二句" || got.Provider != "microsoft" || !slices.Equal(calls, []string{a, b}) {
		t.Fatalf("calls=%d result=%q err=%v", len(calls), got.Text, err)
	}
}

func TestMicrosoftTranslationResplitsOnlyRejectedBlock(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{400, `{"error":{"code":400050}}`},
		{400, `{"error":{"code":400077}}`},
		{413, "request too large"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			var sizes []int
			mockMicrosoftTranslation(t, func(r *http.Request, text string) (*http.Response, error) {
				sizes = append(sizes, len(text))
				if len(sizes) == 2 {
					resp := workshopJSONResponse(r, tc.body)
					resp.StatusCode = tc.status
					return resp, nil
				}
				return workshopJSONResponse(r, `[{"translations":[{"text":"译"}]}]`), nil
			})
			got, err := newConfigTestApp(t).TranslateWorkshopDescription(strings.Repeat("a", 1400))
			if err != nil || got.Text != "译译译" || !slices.Equal(sizes, []int{800, 600, 300, 300}) {
				t.Fatalf("sizes=%v result=%q err=%v", sizes, got.Text, err)
			}
		})
	}
}

func TestMicrosoftTranslationFailureLimits(t *testing.T) {
	for _, tc := range []struct {
		name             string
		status           int
		body, retryAfter string
		wantCalls        int
		wait             time.Duration
	}{
		{"too long", 400, `{"error":{"code":400050}}`, "", 3, 0},
		{"bad request", 400, `{"error":{"code":400074,"message":"400050"}}`, "", 1, 0},
		{"unauthorized", 401, "unauthorized", "", 1, 0},
		{"forbidden", 403, "forbidden", "", 1, 0},
		{"missing delay", 429, "limited", "", 1, 0},
		{"long delay", 429, "limited", "60", 1, 0},
		{"invalid delay", 429, "limited", "invalid", 1, 0},
		{"rate limit", 429, "limited", "2", 1, 0},
		{"unavailable", 503, "busy", "", 2, 300 * time.Millisecond},
		{"malformed", 200, "invalid", "", 1, 0},
		{"empty", 200, "[]", "", 1, 0},
		{"blank translation", 200, `[{"translations":[{"text":" "}]}]`, "", 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start, calls := time.Now(), 0
				mockMicrosoftTranslation(t, func(r *http.Request, text string) (*http.Response, error) {
					calls++
					resp := workshopJSONResponse(r, tc.body)
					resp.StatusCode = tc.status
					resp.Header.Set("Retry-After", tc.retryAfter)
					return resp, nil
				})
				got, err := (&App{}).TranslateWorkshopDescription("abcdefgh")
				if err == nil || got.Text != "" || calls != tc.wantCalls || time.Since(start) != tc.wait {
					t.Fatalf("calls=%d elapsed=%v result=%q err=%v", calls, time.Since(start), got.Text, err)
				}
			})
		})
	}
}

func TestMicrosoftTranslationRateLimitStopsRequests(t *testing.T) {
	for _, tc := range []struct {
		header string
		wait   time.Duration
	}{
		{"", time.Minute},
		{"invalid", time.Minute},
		{"2", 2 * time.Second},
		{"7200", 2 * time.Hour},
		{"http-date", 90 * time.Second},
	} {
		t.Run(tc.header, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := &App{}
				start, calls := time.Now(), 0
				mockMicrosoftTranslation(t, func(r *http.Request, text string) (*http.Response, error) {
					calls++
					if calls != 2 {
						return workshopJSONResponse(r, `[{"translations":[{"text":"译文"}]}]`), nil
					}
					resp := workshopJSONResponse(r, `{"error":{"code":429001}}`)
					resp.StatusCode = http.StatusTooManyRequests
					if tc.header == "http-date" {
						resp.Header.Set("Retry-After", start.Add(tc.wait).UTC().Format(http.TimeFormat))
					} else if tc.header != "" {
						resp.Header.Set("Retry-After", tc.header)
					}
					return resp, nil
				})
				got, err := a.TranslateWorkshopDescription(strings.Repeat("a", 2000))
				if err == nil || got.Text != "" || !strings.Contains(err.Error(), "429001") || calls != 2 || time.Since(start) != 0 {
					t.Fatalf("expected immediate 429 and no partial translation, calls=%d err=%v", calls, err)
				}
				time.Sleep(tc.wait - time.Millisecond)
				if _, err := a.TranslateWorkshopDescription("next paragraph"); err == nil || calls != 2 {
					t.Fatalf("sent another request during cooldown: %d", calls)
				}
				time.Sleep(time.Millisecond)
				if got, err := a.TranslateWorkshopDescription("manual retry"); err != nil || got.Text != "译文" || calls != 3 {
					t.Fatalf("explicit request after cooldown: calls=%d err=%v", calls, err)
				}
			})
		})
	}
}

func TestMicrosoftTranslationNoPartialResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		mockMicrosoftTranslation(t, func(r *http.Request, text string) (*http.Response, error) {
			calls++
			if calls == 2 {
				return workshopJSONResponse(r, `[{"translations":[{"text":"译文"}]}]`), nil
			}
			resp := workshopJSONResponse(r, `{"error":{"code":503000}}`)
			resp.StatusCode = 503
			return resp, nil
		})
		got, err := (&App{}).TranslateWorkshopDescription(strings.Repeat("a", 10000))
		if err == nil || !strings.Contains(err.Error(), "第 2 块") || !strings.Contains(err.Error(), "503000") || got.Text != "" || calls != 3 {
			t.Fatalf("calls=%d result=%q err=%v", calls, got.Text, err)
		}
	})
}

func TestMicrosoftTranslationRequestBudget(t *testing.T) {
	calls := 0
	mockMicrosoftTranslation(t, func(r *http.Request, text string) (*http.Response, error) {
		calls++
		return workshopJSONResponse(r, `[{"translations":[{"text":"译文"}]}]`), nil
	})
	input := strings.Repeat("a", microsoftMaxRequests*microsoftTextLimit+1)
	got, err := (&App{}).TranslateWorkshopDescription(input)
	if err == nil || got.Text != "" || calls != microsoftMaxRequests {
		t.Fatalf("calls=%d result=%q err=%v", calls, got.Text, err)
	}
}

func TestMicrosoftTranslationDeadlines(t *testing.T) {
	for _, tc := range []struct {
		name          string
		latency, want time.Duration
		calls         int
	}{
		{"request", 16 * time.Second, 15 * time.Second, 1},
		{"paragraph", 14 * time.Second, time.Minute, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start, calls := time.Now(), 0
				mockMicrosoftTranslation(t, func(r *http.Request, text string) (*http.Response, error) {
					calls++
					select {
					case <-r.Context().Done():
						return nil, r.Context().Err()
					case <-time.After(tc.latency):
						return workshopJSONResponse(r, `[{"translations":[{"text":"译文"}]}]`), nil
					}
				})
				got, err := (&App{}).TranslateWorkshopDescription(strings.Repeat("a", 22000))
				if !errors.Is(err, context.DeadlineExceeded) || got.Text != "" || calls != tc.calls || time.Since(start) != tc.want {
					t.Fatalf("calls=%d elapsed=%v result=%q err=%v", calls, time.Since(start), got.Text, err)
				}
			})
		})
	}
}
