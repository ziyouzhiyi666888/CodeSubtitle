package llm

// SubLine 表示一行代码的“字幕单元”：中文白话解释 + 风险等级。
// 它是后端与前端、后端与缓存之间唯一的行级数据结构。
type SubLine struct {
	Line       int    `json:"line"`        // 原始文件中的行号，从 1 开始
	ZH         string `json:"zh"`          // 中文白话解释，结构性行（}、空行）允许为空串
	Risk       string `json:"risk"`        // none | warn | danger
	RiskReason string `json:"risk_reason"` // 仅 warn/danger 时有值
}

// 风险等级常量，避免各处写裸字符串。
const (
	RiskNone   = "none"
	RiskWarn   = "warn"
	RiskDanger = "danger"
)

// NormalizeRisk 把模型可能返回的各种写法收敛到三档。
func NormalizeRisk(s string) string {
	switch s {
	case RiskDanger, "DANGER", "Danger", "high", "HIGH", "critical":
		return RiskDanger
	case RiskWarn, "WARN", "Warn", "warning", "WARNING", "medium", "MEDIUM":
		return RiskWarn
	default:
		return RiskNone
	}
}
