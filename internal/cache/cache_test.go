package cache

import (
	"testing"

	"codesubtitle/internal/llm"
)

func TestKeyChangesWithContentAndModel(t *testing.T) {
	c := New(t.TempDir(), t.TempDir())
	k1 := c.Key("deepseek-chat", "https://api.deepseek.com", "go", "plain", "package main")
	k2 := c.Key("deepseek-chat", "https://api.deepseek.com", "go", "plain", "package main")
	k3 := c.Key("qwen-plus", "https://api.deepseek.com", "go", "plain", "package main")
	k4 := c.Key("deepseek-chat", "https://api.deepseek.com", "go", "plain", "package main // changed")
	k5 := c.Key("deepseek-chat", "https://relay.example.com/v1", "go", "plain", "package main")
	k6 := c.Key("deepseek-chat", "https://api.deepseek.com/", "go", "plain", "package main")

	if k1 != k2 {
		t.Error("同样输入应得到同样的 key")
	}
	if k1 == k3 {
		t.Error("换模型必须换 key，否则会串用旧翻译")
	}
	if k1 == k4 {
		t.Error("换内容必须换 key")
	}
	if k1 == k5 {
		t.Error("换接口地址必须换 key，否则会串用同一模型别处的结果")
	}
	if k1 != k6 {
		t.Error("结尾斜杠不应造成两份缓存")
	}
	if k1 == c.Key("deepseek-chat", "https://api.deepseek.com", "python", "plain", "package main") {
		t.Error("换语言必须换 key，否则同一份内容会用错语言的提示词结果")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	c := New(t.TempDir(), t.TempDir())
	key := c.Key("deepseek-chat", "https://api.deepseek.com", "go", "plain", "code")
	subs := []llm.SubLine{
		{Line: 1, ZH: "第一行", Risk: llm.RiskNone},
		{Line: 2, ZH: "删文件", Risk: llm.RiskDanger, RiskReason: "会删数据"},
	}
	if err := c.Save(key, "deepseek-chat", "a.go", subs); err != nil {
		t.Fatalf("写缓存失败: %v", err)
	}
	got, ok := c.Load(key, 2)
	if !ok {
		t.Fatal("应命中缓存")
	}
	if len(got) != 2 || got[1].Risk != llm.RiskDanger {
		t.Fatalf("缓存内容不对: %+v", got)
	}
}

func TestLoadRejectsMismatchedLength(t *testing.T) {
	c := New(t.TempDir(), t.TempDir())
	key := c.Key("m", "https://x", "go", "plain", "code")
	_ = c.Save(key, "m", "a.go", []llm.SubLine{{Line: 1, ZH: "x"}})
	if _, ok := c.Load(key, 99); ok {
		t.Fatal("行数不匹配时不应命中缓存")
	}
}

// 全空字幕（行数对得上但没有一行有内容）必须当未命中，否则空白会被永久固化。
func TestLoadRejectsAllEmptyLines(t *testing.T) {
	c := New(t.TempDir(), t.TempDir())
	key := c.Key("m", "https://x", "go", "plain", "code")
	_ = c.Save(key, "m", "a.go", []llm.SubLine{
		{Line: 1, Risk: llm.RiskNone},
		{Line: 2, Risk: llm.RiskNone},
	})
	if _, ok := c.Load(key, 2); ok {
		t.Fatal("全空字幕不应命中缓存")
	}
}

func TestLoadMissingKey(t *testing.T) {
	c := New(t.TempDir(), t.TempDir())
	if _, ok := c.Load("deadbeef", 1); ok {
		t.Fatal("不存在的缓存不应命中")
	}
}

func TestAllEmpty(t *testing.T) {
	if !AllEmpty([]llm.SubLine{{Line: 1, ZH: " "}, {Line: 2, ZH: "", Risk: llm.RiskNone}}) {
		t.Error("全空结果应判为 AllEmpty")
	}
	if AllEmpty([]llm.SubLine{{Line: 1, ZH: "有字幕"}}) {
		t.Error("有字幕不能判为 AllEmpty")
	}
	if AllEmpty([]llm.SubLine{{Line: 1, ZH: "", Risk: llm.RiskDanger}}) {
		t.Error("带风险标记的行不能判为全空")
	}
}

// 风险字段缺省（空串）也必须算全空：否则这类结果会被写进缓存再读不回来。
func TestAllEmptyTreatsBlankRiskAsNone(t *testing.T) {
	if !AllEmpty([]llm.SubLine{{Line: 1, ZH: "", Risk: ""}}) {
		t.Error("Risk 为空串时应视为 none")
	}
}

func TestKeyChangesWithTone(t *testing.T) {
	c := New(t.TempDir(), t.TempDir())
	plain := c.Key("deepseek-chat", "https://api.deepseek.com", "go", "plain", "package main")
	tech := c.Key("deepseek-chat", "https://api.deepseek.com", "go", "tech", "package main")
	if plain == tech {
		t.Error("换了字幕风格必须换缓存键，否则会读到另一档的旧字幕")
	}
	empty := c.Key("deepseek-chat", "https://api.deepseek.com", "go", "", "package main")
	if empty != plain {
		t.Error("空档位应归一化为 plain")
	}
}
