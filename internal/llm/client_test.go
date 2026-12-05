package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseAlignsByLineNumber(t *testing.T) {
	raw := "```json\n[{\"line\":1,\"zh\":\"把系统工具请进来\",\"risk\":\"none\",\"risk_reason\":\"\"}," +
		"{\"line\":3,\"zh\":\"把整个目录删掉\",\"risk\":\"danger\",\"risk_reason\":\"会永久删除文件\"}]\n```"

	subs, err := Parse(raw, 1, 4)
	if err != nil {
		t.Fatalf("Parse 不应报错: %v", err)
	}
	if len(subs) != 4 {
		t.Fatalf("应补足 4 行，实际 %d", len(subs))
	}
	if subs[0].ZH != "把系统工具请进来" {
		t.Errorf("第 1 行字幕错位: %q", subs[0].ZH)
	}
	if subs[1].ZH != "" || subs[1].Line != 2 {
		t.Errorf("第 2 行应补空且行号正确，实际 %+v", subs[1])
	}
	if subs[2].Risk != RiskDanger || subs[2].RiskReason == "" {
		t.Errorf("第 3 行风险未识别: %+v", subs[2])
	}
}

func TestParseDropsOutOfRangeLines(t *testing.T) {
	raw := `[{"line":99,"zh":"越界内容","risk":"none"}]`
	subs, err := Parse(raw, 1, 3)
	if err != nil {
		t.Fatalf("越界不应报错: %v", err)
	}
	for _, s := range subs {
		if s.ZH != "" {
			t.Fatalf("越界内容污染了第 %d 行: %q", s.Line, s.ZH)
		}
	}
}

func TestParseRescuesTruncatedArray(t *testing.T) {
	// 模型少写了一个 ]，逐对象兜底应当救回两行。
	raw := `[{"line":1,"zh":"甲"},{"line":2,"zh":"乙"}`
	subs, err := Parse(raw, 1, 2)
	if err != nil {
		t.Fatalf("截断数组应能兜底: %v", err)
	}
	if subs[0].ZH != "甲" || subs[1].ZH != "乙" {
		t.Fatalf("兜底结果不对: %+v", subs)
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	if _, err := Parse("抱歉，我无法完成这个请求。", 1, 3); err == nil {
		t.Fatal("纯文本应返回错误")
	}
}

func TestNormalizeRisk(t *testing.T) {
	cases := map[string]string{
		"danger": "danger", "DANGER": "danger", "high": "danger",
		"warn": "warn", "warning": "warn", "": "none", "none": "none", "随便写": "none",
	}
	for in, want := range cases {
		if got := NormalizeRisk(in); got != want {
			t.Errorf("NormalizeRisk(%q)=%q，期望 %q", in, got, want)
		}
	}
}

func TestTranslateStreaming(t *testing.T) {
	payloads := []string{
		`[{"line":1,"zh":"打印一行字",`,
		`"risk":"none","risk_reason":""}]`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("请求路径不对: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("鉴权头不对: %q", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("测试服务器需要 Flusher")
		}
		for _, p := range payloads {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", p)
			flusher.Flush()
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "test-key", "test-model")
	subs, err := c.Translate(context.Background(), "go", 1, []string{`fmt.Println("hi")`})
	if err != nil {
		t.Fatalf("流式翻译失败: %v", err)
	}
	if len(subs) != 1 || subs[0].ZH != "打印一行字" {
		t.Fatalf("字幕结果不对: %+v", subs)
	}
}

func TestEndpointJoin(t *testing.T) {
	cases := map[string]string{
		"https://api.deepseek.com":                          "https://api.deepseek.com/chat/completions",
		"https://api.deepseek.com/":                         "https://api.deepseek.com/chat/completions",
		"https://dashscope.aliyuncs.com/compatible-mode/v1": "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions",
		"http://x/v1/chat/completions":                      "http://x/v1/chat/completions",
	}
	for in, want := range cases {
		if got := New(in, "k", "m").Endpoint(); got != want {
			t.Errorf("Endpoint(%q)=%q，期望 %q", in, got, want)
		}
	}
}

func TestSupportsTemperature(t *testing.T) {
	if supportsTemperature("deepseek-reasoner") {
		t.Error("推理模型不应设置 temperature")
	}
	if !supportsTemperature("deepseek-chat") {
		t.Error("普通模型应设置 temperature")
	}
}
