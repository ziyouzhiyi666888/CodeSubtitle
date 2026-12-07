package llm

import (
	"strings"
	"testing"
)

func TestNormalizeTone(t *testing.T) {
	cases := map[string]string{
		"":         TonePlain,
		"plain":    TonePlain,
		"plain ":   TonePlain,
		"tech":     ToneTech,
		" TECH ":   ToneTech,
		"whatever": TonePlain,
	}
	for in, want := range cases {
		if got := NormalizeTone(in); got != want {
			t.Errorf("NormalizeTone(%q)=%q，期望 %q", in, got, want)
		}
	}
}

func TestSystemPromptPlainForbidsJargon(t *testing.T) {
	plain := SystemPrompt("go", TonePlain)
	for _, w := range []string{"函数", "句柄", "回调", "闭包", "大白话"} {
		if !strings.Contains(plain, w) {
			t.Errorf("大白话提示词应包含 %q", w)
		}
	}
	tech := SystemPrompt("go", ToneTech)
	if tech == plain {
		t.Error("两档提示词不应相同")
	}
	if strings.Contains(tech, "禁用下列词") {
		t.Error("专业档不应带大白话禁词规则")
	}
}
