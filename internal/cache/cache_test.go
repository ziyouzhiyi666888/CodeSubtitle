package cache

import (
	"testing"

	"codesubtitle/internal/llm"
)

func TestKeyChangesWithContentAndModel(t *testing.T) {
	c := New(t.TempDir(), t.TempDir())
	k1 := c.Key("deepseek-chat", "package main")
	k2 := c.Key("deepseek-chat", "package main")
	k3 := c.Key("qwen-plus", "package main")
	k4 := c.Key("deepseek-chat", "package main // changed")

	if k1 != k2 {
		t.Error("同样输入应得到同样的 key")
	}
	if k1 == k3 {
		t.Error("换模型必须换 key，否则会串用旧翻译")
	}
	if k1 == k4 {
		t.Error("换内容必须换 key")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	c := New(t.TempDir(), t.TempDir())
	key := c.Key("deepseek-chat", "code")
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
	key := c.Key("m", "code")
	_ = c.Save(key, "m", "a.go", []llm.SubLine{{Line: 1, ZH: "x"}})
	if _, ok := c.Load(key, 99); ok {
		t.Fatal("行数不匹配时不应命中缓存")
	}
}

func TestLoadMissingKey(t *testing.T) {
	c := New(t.TempDir(), t.TempDir())
	if _, ok := c.Load("deadbeef", 1); ok {
		t.Fatal("不存在的缓存不应命中")
	}
}
