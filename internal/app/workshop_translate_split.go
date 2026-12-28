package app

import (
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/rivo/uniseg"
)

type microsoftTextPart struct {
	text    string
	literal bool // 保留分块处的空白和无法单独翻译的内容。
}

func microsoftTextUnits(text string) int {
	units := 0
	for _, r := range text {
		units += utf16.RuneLen(r)
	}
	return units
}

// 标签和术语对应前端 workshop/detail-translation-text.js。
// 在整段中匹配，避免只看当前窗口时截短 URL 或漏掉跨界的术语。
const microsoftTagName = `(?:[a-z0-9][a-z0-9.+/_:-]{0,31}|Source Engine|Steam Workshop|No HUD|\d+\s+(?:Players|Survivors)|(?:VScript|RNG|HD|4K)[ :,-]+[a-z0-9 +/_:-]{1,32})`

var microsoftProtectedText = regexp.MustCompile(
	// 保留 URL 中的括号和查询参数数组（例如 requiredtags[]）。
	`(?i)(?:https?://|www\.)(?:[^\s\pZ<>"'()\[\]【】]|\([^\s\pZ<>"'()]*\)|\[[^\s\pZ<>"'\[\]]*\])+|` +
		`\[[ \t]*` + microsoftTagName + `[ \t]*\]|【[ \t]*` + microsoftTagName + `[ \t]*】|` +
		`\b(?:Bill|Francis|Louis|Zoey|Coach|Ellis|Nick|Rochelle|Tank|Witch|Hunter|Smoker|Boomer|Charger|Jockey|Spitter|` +
		`AK[- ]?(?:47|74)|AKM|M16(?:A[1-4])?|M4(?:A1)?|SG[- ]?552|SCAR(?:[- ][HL])?|M60|` +
		`Uzi|MAC[- ]?10|MP[- ]?5(?:SD)?|Mini[- ]?14|AWP|SPAS(?:[- ]?12)?|M1014|` +
		`Glock(?:[- ]?\d{2})?|Desert Eagle|P90|UMP[- ]?45|SSG[- ]?08|` +
		`VScript|L4D2?|Source Engine|SourceMod|Squirrel|Steam Workshop|Steam|RNG|HUD|VPK|VTF|VMT|BSP|MDL)\b`,
)

func splitMicrosoftText(text string, limit int) []microsoftTextPart {
	spans := microsoftProtectedText.FindAllStringIndex(text, -1)
	var parts []microsoftTextPart
	for start := 0; start < len(text); {
		end, literal := nextMicrosoftPart(text, start, limit, spans)
		if len(spans) > 0 && spans[0][0] == start && spans[0][1] == end {
			literal = true // 这个块仅含一个受保护的术语。
		}
		parts = append(parts, microsoftTextPart{text: text[start:end], literal: literal})
		for len(spans) > 0 && spans[0][1] <= end {
			spans = spans[1:]
		}
		start = end
	}
	return parts
}

// 所有位置均是原文的字节偏移，仅用 UTF-16 单元数控制请求大小。
func nextMicrosoftPart(text string, start, limit int, spans [][]int) (int, bool) {
	clusters := uniseg.NewGraphemes(text[start:])
	last, preferred := start, start
	units, priority := 0, 0
	for clusters.Next() {
		_, offset := clusters.Positions()
		end := start + offset
		units += microsoftTextUnits(clusters.Str())
		if units > limit && last > start {
			if preferred > start {
				return preferred, false
			}
			return last, false
		}

		for len(spans) > 0 && spans[0][1] <= end {
			spans = spans[1:]
		}
		if len(spans) > 0 && spans[0][0] < end {
			continue // 不能在保护范围内切开。
		}
		if units > limit {
			return end, true // 单个字素簇或保护串已经超过预算。
		}

		space := strings.TrimSpace(clusters.Str()) == ""
		if space && last == start {
			for clusters.Next() && strings.TrimSpace(clusters.Str()) == "" {
				_, offset = clusters.Positions()
			}
			return start + offset, true
		}
		if !space {
			last = end
		}

		// 只在后半个窗口内优选自然边界，避免开头的短句产生过多小请求。
		if units < limit/2 {
			continue
		}
		rank := 0
		switch {
		case clusters.LineBreak() == uniseg.LineMustBreak:
			rank = 5
		case clusters.IsSentenceBoundary():
			rank = 4
		case strings.Contains(",;，；、", clusters.Str()) && clusters.IsWordBoundary():
			rank = 3
		case space:
			rank = 2
		case clusters.IsWordBoundary():
			rank = 1
		}
		if rank > 0 && rank >= priority {
			preferred, priority = last, rank
		}
	}
	return last, false
}
