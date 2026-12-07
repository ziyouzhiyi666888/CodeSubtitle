package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseAlignsByLineNumber(t *testing.T) {
	raw := "```json\n[{\"line\":1,\"zh\":\"把系统工具请进来\",\"risk\":\"none\",\"risk_reason\":\"\"}," +
		"{\"line\":3,\"zh\":\"把整个目录删掉\",\"risk\":\"danger\",\"risk_reason\":\"会永久删除文件\"}]\n```"

	subs, matched, err := Parse(raw, 1, 4)
	if err != nil {
		t.Fatalf("Parse 不应报错: %v", err)
	}
	if matched != 2 {
		t.Errorf("应命中 2 行，实际 %d", matched)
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

// 全部行号越界 = 模型编号方式错了，必须报错，
// 否则整批空白会被当作成功结果写进缓存。
func TestParseRejectsAllOutOfRange(t *testing.T) {
	raw := `[{"line":99,"zh":"越界内容","risk":"none"}]`
	if _, matched, err := Parse(raw, 1, 3); err == nil {
		t.Fatalf("全部越界应报错，matched=%d", matched)
	}
}

// 模型按 1..60 相对编号返回，但这一批其实从 61 行开始。
func TestParseRejectsRelativeNumbering(t *testing.T) {
	raw := `[{"line":1,"zh":"甲"},{"line":2,"zh":"乙"}]`
	if _, matched, err := Parse(raw, 61, 2); err == nil {
		t.Fatalf("相对编号应报错，matched=%d", matched)
	}
}

// 模型从 0 开始编号：整批会前移一行，必须报错重试，不能当“部分成功”放行。
func TestParseRejectsZeroBasedNumbering(t *testing.T) {
	raw := `[{"line":0,"zh":"甲"},{"line":1,"zh":"乙"}]`
	if _, matched, err := Parse(raw, 1, 2); err == nil {
		t.Fatalf("0 起编号应报错，matched=%d", matched)
	}
}

// 真正的 0 起场景：第二批本应 61-120，模型给了 60..119。
func TestParseRejectsZeroBasedSecondBatch(t *testing.T) {
	raw := `[{"line":60,"zh":"甲"},{"line":61,"zh":"乙"}]`
	if _, _, err := Parse(raw, 61, 2); err == nil {
		t.Fatal("第二批 0 起编号（从 60 开始）应报错，否则整批串行")
	}
}

// 部分命中：允许返回，但 matched 必须小于本批行数，交给上层拒绝写缓存。
func TestParseReportsPartialCoverage(t *testing.T) {
	raw := `[{"line":1,"zh":"甲"}]`
	_, matched, err := Parse(raw, 1, 5)
	if err != nil {
		t.Fatalf("部分命中不应报错: %v", err)
	}
	if matched != 1 {
		t.Fatalf("matched 应为 1，实际 %d", matched)
	}
}

func TestParseRescuesTruncatedArray(t *testing.T) {
	// 模型少写了一个 ]，逐对象兜底应当救回两行。
	raw := `[{"line":1,"zh":"甲"},{"line":2,"zh":"乙"}`
	subs, matched, err := Parse(raw, 1, 2)
	if err != nil {
		t.Fatalf("截断数组应能兜底: %v", err)
	}
	if matched != 2 {
		t.Fatalf("应命中 2 行，实际 %d", matched)
	}
	if subs[0].ZH != "甲" || subs[1].ZH != "乙" {
		t.Fatalf("兜底结果不对: %+v", subs)
	}
}

// zh 里带花括号（模板字符串在代码字幕里很常见），兜底扫描不能被它截断。
func TestParseHandlesBracesInsideString(t *testing.T) {
	raw := `[{"line":1,"zh":"格式化字符串 {x} 和 {y}"},{"line":2,"zh":"乙"}`
	subs, matched, err := Parse(raw, 1, 2)
	if err != nil {
		t.Fatalf("含花括号的字幕不应报错: %v", err)
	}
	if matched != 2 || subs[0].ZH != "格式化字符串 {x} 和 {y}" {
		t.Fatalf("花括号字幕解析不对: matched=%d %+v", matched, subs)
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	if _, _, err := Parse("抱歉，我无法完成这个请求。", 1, 3); err == nil {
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
	subs, matched, err := c.Translate(context.Background(), "go", "plain", 1, []string{`fmt.Println("hi")`})
	if err != nil {
		t.Fatalf("流式翻译失败: %v", err)
	}
	if matched != 1 || len(subs) != 1 || subs[0].ZH != "打印一行字" {
		t.Fatalf("字幕结果不对: %+v", subs)
	}
}

// finish_reason=length 说明输出被截断，必须当失败处理，不能把半截 JSON 当成功。
// 内容刻意可解析：只有 strict 判定生效时本用例才会挂，靠 Parse 兜底不算数。
func TestTranslateRejectsTruncatedStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", `[{"line":1,"zh":"甲"}]`)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "k", "m")
	if _, _, err := c.Translate(context.Background(), "go", "plain", 1, []string{"x"}); err == nil {
		t.Fatal("输出被截断时应报错")
	}
}

// 「测试连接」只发 max_tokens=1，截断是正常现象，不能因此判失败。
func TestPingToleratesTruncatedReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"h"},"finish_reason":"length"}]}`)
	}))
	defer srv.Close()

	if _, err := New(srv.URL, "k", "m").Ping(context.Background()); err != nil {
		t.Fatalf("Ping 不应因截断失败: %v", err)
	}
}

// 回归：模型多回了一条 from-1 的上边界行，但 from..from+count-1 全覆盖，
// 这是正常结果，不能被 0 起判定误杀。
func TestParseAcceptsExtraBoundaryLine(t *testing.T) {
	raw := `[{"line":60,"zh":"上一行"},{"line":61,"zh":"甲"},{"line":62,"zh":"乙"}]`
	subs, matched, err := Parse(raw, 61, 2)
	if err != nil {
		t.Fatalf("多回一条上边界行不应报错: %v", err)
	}
	if matched != 2 || subs[0].ZH != "甲" || subs[1].ZH != "乙" {
		t.Fatalf("对齐结果不对: matched=%d %+v", matched, subs)
	}
}

// 非流式响应被截断时（strict=true），Translate 必须当失败。
// 同流式用例：payload 本身合法且够用，只有 finish_reason 判定在起作用。
func TestTranslateRejectsTruncatedWhole(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"[{\"line\":1,\"zh\":\"甲\"}]"},"finish_reason":"length"}]}`)
	}))
	defer srv.Close()

	if _, _, err := New(srv.URL, "k", "m").Translate(context.Background(), "go", "plain", 1, []string{"x"}); err == nil {
		t.Fatal("非流式截断应报错")
	}
}

// 真正的 60 行批量：模型多回一条 from-1 上边界行，必须 60 行全中。
func TestParseAcceptsExtraBoundaryLineFullBatch(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	b.WriteString(`{"line":60,"zh":"上一行"}`)
	for ln := 61; ln <= 120; ln++ {
		fmt.Fprintf(&b, `,{"line":%d,"zh":"行%d"}`, ln, ln)
	}
	b.WriteString("]")

	subs, matched, err := Parse(b.String(), 61, 60)
	if err != nil {
		t.Fatalf("60 行批次多回一条边界行不应报错: %v", err)
	}
	if matched != 60 || len(subs) != 60 || subs[0].Line != 61 || subs[59].Line != 120 {
		t.Fatalf("对齐结果不对: matched=%d len=%d", matched, len(subs))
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
