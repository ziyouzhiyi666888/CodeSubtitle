package translate

import (
	"testing"

	"codesubtitle/internal/llm"
)

func makeCode(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "line"
	}
	return out
}

func TestSplitShortFileStaysOneBatch(t *testing.T) {
	b := Split(makeCode(50), 80, 60)
	if len(b) != 1 {
		t.Fatalf("短文件应只有 1 批，实际 %d", len(b))
	}
	if b[0].From != 1 || b[0].To != 50 {
		t.Fatalf("批次范围不对: %+v", b[0])
	}
}

func TestSplitLongFile(t *testing.T) {
	b := Split(makeCode(200), 80, 60)
	if len(b) != 4 {
		t.Fatalf("200 行应切成 4 批，实际 %d", len(b))
	}
	want := [][2]int{{1, 60}, {61, 120}, {121, 180}, {181, 200}}
	for i, w := range want {
		if b[i].From != w[0] || b[i].To != w[1] {
			t.Errorf("第 %d 批范围 %d-%d，期望 %d-%d", i, b[i].From, b[i].To, w[0], w[1])
		}
	}
	if len(b[3].Lines) != 20 {
		t.Errorf("末批行数应为 20，实际 %d", len(b[3].Lines))
	}
}

func TestSplitBoundary(t *testing.T) {
	if got := len(Split(makeCode(80), 80, 60)); got != 1 {
		t.Errorf("正好 80 行应不切分，实际 %d 批", got)
	}
	if got := len(Split(makeCode(81), 80, 60)); got != 2 {
		t.Errorf("81 行应切成 2 批，实际 %d 批", got)
	}
}

func TestApplyIgnoresOutOfRange(t *testing.T) {
	dst := make([]llm.SubLine, 3)
	Apply(dst, []llm.SubLine{
		{Line: 1, ZH: "一"},
		{Line: 5, ZH: "越界"},
		{Line: 0, ZH: "零"},
	})
	if dst[0].ZH != "一" {
		t.Fatalf("第 1 行未写入: %+v", dst)
	}
}

// 生产常量必须真的生效：61 行切 60+1，60 行整批。
func TestSplitUsesProductionThreshold(t *testing.T) {
	b := Split(makeCode(61), Threshold, BatchSize)
	if len(b) != 2 || b[0].From != 1 || b[0].To != 60 || b[1].From != 61 || b[1].To != 61 {
		t.Fatalf("61 行应切成 60+1，实际 %+v", b)
	}
	if len(Split(makeCode(60), Threshold, BatchSize)) != 1 {
		t.Error("60 行应整批不切")
	}
}
