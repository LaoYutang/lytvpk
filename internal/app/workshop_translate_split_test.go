package app

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestMicrosoftTextUnits(t *testing.T) {
	for text, want := range map[string]int{
		"": 0, "a中\r\n": 4, "e\u0301": 2, "🧑🏽‍💻": 7, "🇨🇳": 4,
	} {
		if got := microsoftTextUnits(text); got != want {
			t.Errorf("units(%q) = %d, want %d", text, got, want)
		}
	}
}

func checkMicrosoftSplit(t *testing.T, text string, limit int) []microsoftTextPart {
	t.Helper()
	parts := splitMicrosoftText(text, limit)
	var joined strings.Builder
	for i, part := range parts {
		if part.text == "" {
			t.Fatalf("empty part at index %d", i)
		}
		if !part.literal {
			units := len(utf16.Encode([]rune(part.text)))
			if units > limit || strings.TrimSpace(part.text) == "" {
				t.Fatalf("invalid request %d (%d units): %.40q", i, units, part.text)
			}
		}
		joined.WriteString(part.text)
	}
	if joined.String() != text {
		t.Fatal("parts did not reconstruct original text")
	}
	return parts
}

func TestMicrosoftSplitRequestSize(t *testing.T) {
	for _, text := range []string{
		strings.Repeat("a", 1601), strings.Repeat("翻", 1601), strings.Repeat("🤖", 801),
	} {
		parts := checkMicrosoftSplit(t, text, microsoftTextLimit)
		if len(parts) != 3 || microsoftTextUnits(parts[0].text) != 800 || microsoftTextUnits(parts[1].text) != 800 {
			t.Errorf("expected two full chunks and a remainder for %.5q", text)
		}
	}
}

func TestMicrosoftSplitNaturalBreaks(t *testing.T) {
	for _, tc := range []struct {
		first, separator, last string
		limit                  int
	}{
		{"first line", "\r\n  ", "more words", 19},
		{"First ends.", "  ", "Next words", 18},
		{"First part;", " ", "and more words", 19},
		{"第一处停顿，", "", "还有许多下文", 9},
		{"one two", "\t ", "three", 11},
		{"one", strings.Repeat(" ", 25), "two", 10},
		{"第一句结束。", "", "这里还有下文", 9},
	} {
		parts := checkMicrosoftSplit(t, tc.first+tc.separator+tc.last, tc.limit)
		want := []microsoftTextPart{{text: tc.first}}
		if tc.separator != "" {
			want = append(want, microsoftTextPart{text: tc.separator, literal: true})
		}
		want = append(want, microsoftTextPart{text: tc.last})
		if !slices.Equal(parts, want) {
			t.Errorf("got %+v, want %+v", parts, want)
		}
	}
}

func TestMicrosoftSplitKeepsAtomicText(t *testing.T) {
	for _, atom := range []string{
		"e\u0301", "👩🏽‍💻", "🇨🇳", "https://example.test/path?q=one&b=two", "www.example.test/path",
		"https://example.test/wiki/Name_(demo)?requiredtags[]=test",
		"[VScript: example]", "【No HUD】", "Source Engine", "Steam Workshop", "Desert Eagle", "AK-47", "MP 5SD",
	} {
		t.Run(atom, func(t *testing.T) {
			size := microsoftTextUnits(atom)
			for _, limit := range []int{size - 1, size, size + 3} {
				parts := checkMicrosoftSplit(t, "before "+atom+" after", limit)
				found := false
				for _, part := range parts {
					if strings.Contains(part.text, atom) {
						found = true
						if size > limit && (!part.literal || part.text != atom) {
							t.Fatal("oversize atom sent for translation")
						}
					}
				}
				if !found {
					t.Fatalf("split protected text at limit %d: %+v", limit, parts)
				}
			}
		})
	}
}

func TestMicrosoftSplitOversizedURL(t *testing.T) {
	url := "https://example.test/" + strings.Repeat("a", 5000)
	parts := checkMicrosoftSplit(t, "before\n"+url+"\nafter", microsoftTextLimit)
	want := []microsoftTextPart{{text: "before"}, {text: "\n", literal: true}, {text: url, literal: true}, {text: "\n", literal: true}, {text: "after"}}
	if !slices.Equal(parts, want) {
		t.Fatal("expected oversized URL and its line separators to pass through untranslated")
	}
}
