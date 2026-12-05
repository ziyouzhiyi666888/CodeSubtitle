package llm

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// looseSub 用来接住模型的花式输出：line 可能是数字，也可能是字符串。
type looseSub struct {
	Line       interface{} `json:"line"`
	ZH         string      `json:"zh"`
	Risk       string      `json:"risk"`
	RiskReason string      `json:"risk_reason"`
}

// Parse 把模型的原始输出变成严格对齐的一段字幕。
//
// 这里是整个项目的“防串行”核心：提示词只能降低出错概率，
// 真正保证对齐的是这一段——按 line 落位、缺失行补空、越界行丢弃。
func Parse(raw string, from, count int) ([]SubLine, error) {
	objs := decodeObjects(stripFence(raw))
	if len(objs) == 0 {
		return nil, fmt.Errorf("模型返回的内容里找不到可解析的 JSON 对象，原文开头：%s", preview(raw))
	}

	byLine := make(map[int]SubLine, count)
	for _, o := range objs {
		ln := toInt(o.Line)
		if ln < from || ln >= from+count {
			continue // 越界行号直接丢弃，绝不污染别的行
		}
		s := SubLine{
			Line:       ln,
			ZH:         cleanZH(o.ZH),
			Risk:       NormalizeRisk(o.Risk),
			RiskReason: strings.TrimSpace(o.RiskReason),
		}
		if s.Risk == RiskNone {
			s.RiskReason = ""
		}
		byLine[ln] = s
	}

	out := make([]SubLine, 0, count)
	for i := 0; i < count; i++ {
		ln := from + i
		if s, ok := byLine[ln]; ok {
			out = append(out, s)
			continue
		}
		// 模型漏了这一行：补一条空字幕，界面保持整齐，不报错。
		out = append(out, SubLine{Line: ln, Risk: RiskNone})
	}
	return out, nil
}

// stripFence 去掉 ```json ... ``` 包裹，以及数组前后的解释性文字。
func stripFence(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "["); i >= 0 {
		if j := strings.LastIndex(s, "]"); j > i {
			return s[i : j+1]
		}
		return s[i:] // 被截断的数组，交给逐对象兜底
	}
	return s
}

// decodeObjects 先按整体数组解析，失败则退化为逐个花括号对象提取。
// 这样即使模型少写了一个 ]，也能救回大部分内容。
func decodeObjects(s string) []looseSub {
	var arr []looseSub
	if err := json.Unmarshal([]byte(s), &arr); err == nil && len(arr) > 0 {
		return arr
	}

	// 兜底：容忍对象内部有嵌套花括号的情况很少见，这里只处理常规一行一个对象。
	re := regexp.MustCompile(`\{[^{}]*\}`)
	matches := re.FindAllString(s, -1)
	out := make([]looseSub, 0, len(matches))
	for _, m := range matches {
		var o looseSub
		if json.Unmarshal([]byte(m), &o) == nil {
			out = append(out, o)
		}
	}
	return out
}

func toInt(v interface{}) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n
		}
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return int(n)
		}
	}
	return -1
}

// cleanZH 收敛字幕文本：压掉换行和多余空格，去掉模型偶尔加的引号。
func cleanZH(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"'“”`)
	return s
}

func preview(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 120 {
		return s[:120] + "..."
	}
	return s
}
