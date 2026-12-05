package llm

import (
	"encoding/json"
	"fmt"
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
//
// 第二个返回值 matched 是真正落在 [from, from+count) 里的行数。
// 调用方必须看它：matched 为 0 说明这一批整批跑偏（相对编号、0 起编号、
// 或者模型答非所问），此时绝不能再当成功写进缓存。
func Parse(raw string, from, count int) ([]SubLine, int, error) {
	objs := decodeObjects(stripFence(raw))
	if len(objs) == 0 {
		return nil, 0, fmt.Errorf("模型返回的内容里找不到可解析的 JSON 对象，原文开头：%s", preview(raw))
	}

	byLine := make(map[int]SubLine, count)
	minLn, maxLn := -1, -1
	for _, o := range objs {
		ln := toInt(o.Line)
		if ln >= 0 {
			if minLn < 0 || ln < minLn {
				minLn = ln
			}
			if ln > maxLn {
				maxLn = ln
			}
		}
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

	// 0 起编号：整批从 from-1 开始、到 from+count-2 结束、且恰好少一行。
	// 三个条件同时成立才算，避免「多回了一条 from-1 的上边界行」被误杀。
	if minLn == from-1 && maxLn == from+count-2 && len(byLine) == count-1 {
		return nil, 0, fmt.Errorf("模型从第 %d 行开始编号（本批应从第 %d 行起），整批会错位，作废重试", minLn, from)
	}

	// 一行都没落进来：模型编号方式错了（常见是相对编号）。
	// 这种结果必须当失败处理，否则整批空白会被写进缓存永久固化。
	if len(byLine) == 0 {
		return nil, 0, fmt.Errorf("模型返回的行号全部落在 %d-%d 之外，疑似相对编号或 0 起编号，本批作废", from, from+count-1)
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
	return out, len(byLine), nil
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

// decodeObjects 先按整体数组解析，失败则退化为按花括号配对逐个提取。
// 用配对扫描而不是正则，是因为正则遇到 zh 里带 {} 的模板字符串会截断对象。
func decodeObjects(s string) []looseSub {
	var arr []looseSub
	if err := json.Unmarshal([]byte(s), &arr); err == nil && len(arr) > 0 {
		return arr
	}

	var out []looseSub
	depth, start := 0, -1
	inStr, escaped := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			if escaped {
				escaped = false
				continue
			}
			switch c {
			case '\\':
				escaped = true
			case '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			if depth == 0 {
				start = i
			}
			depth++
		case '}':
			if depth == 0 {
				continue
			}
			depth--
			if depth == 0 && start >= 0 {
				var o looseSub
				if json.Unmarshal([]byte(s[start:i+1]), &o) == nil {
					out = append(out, o)
				}
				start = -1
			}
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
