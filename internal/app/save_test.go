package app

import (
	"context"
	"testing"

	"codesubtitle/internal/llm"
)

func TestShouldSave(t *testing.T) {
	ok := []llm.SubLine{{Line: 1, ZH: "有字幕"}}
	blank := []llm.SubLine{{Line: 1, ZH: " "}, {Line: 2, ZH: "", Risk: ""}}

	cases := []struct {
		name     string
		allOK    bool
		allFull  bool
		ctxErr   error
		full     []llm.SubLine
		wantSave bool
		wantNone bool
	}{
		{"全对齐", true, true, nil, ok, true, false},
		{"有批次失败", false, true, nil, ok, false, false},
		{"有批次没对齐", true, false, nil, ok, false, false},
		{"请求被取消", true, true, context.Canceled, ok, false, false},
		{"全空", true, true, nil, blank, false, true},
	}
	for _, c := range cases {
		save, empty := shouldSave(c.allOK, c.allFull, c.ctxErr, c.full)
		if save != c.wantSave || empty != c.wantNone {
			t.Errorf("%s: got save=%v empty=%v, want save=%v empty=%v",
				c.name, save, empty, c.wantSave, c.wantNone)
		}
	}
}

// 失败 + 全空同时出现时，不能让「全空」掩盖真正的失败。
func TestShouldSaveFailureWinsOverEmpty(t *testing.T) {
	blank := []llm.SubLine{{Line: 1, ZH: ""}}
	if save, empty := shouldSave(false, true, nil, blank); save || empty {
		t.Fatalf("失败且全空应返回 (false,false)，实际 (%v,%v)", save, empty)
	}
}
