package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client 是一个最小可用的 OpenAI 兼容接口客户端。
// 只依赖 net/http，不引第三方 SDK，保证整包可编译成单个 exe。
type Client struct {
	BaseURL string
	APIKey  string
	Model   string
	HTTP    *http.Client
}

// New 构造客户端。base 允许带或不带 /v1，也允许用户直接粘完整的 /chat/completions。
func New(base, key, model string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(strings.TrimSpace(base), "/"),
		APIKey:  strings.TrimSpace(key),
		Model:   strings.TrimSpace(model),
		HTTP:    &http.Client{Timeout: 180 * time.Second},
	}
}

// Endpoint 拼出对话补全地址。
func (c *Client) Endpoint() string {
	if c.BaseURL == "" {
		return ""
	}
	if strings.HasSuffix(c.BaseURL, "/chat/completions") {
		return c.BaseURL
	}
	return c.BaseURL + "/chat/completions"
}

// modelsEndpoint 拼出模型列表地址，用于界面上的“刷新可用模型”。
func (c *Client) modelsEndpoint() string {
	base := strings.TrimSuffix(c.BaseURL, "/chat/completions")
	return base + "/models"
}

// APIError 保留状态码，方便上层区分“密钥错”和“网络错”。
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("接口返回 %d：%s", e.StatusCode, e.Message)
}

func (c *Client) post(ctx context.Context, payload interface{}) (*http.Response, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Accept", "text/event-stream, application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("连不上接口地址，检查网络、代理或域名是否写错（%v）", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, &APIError{StatusCode: resp.StatusCode, Message: friendlyMessage(resp.StatusCode, string(raw))}
	}
	return resp, nil
}

// friendlyMessage 把接口报错翻译成人话，避免界面直接甩英文堆栈。
func friendlyMessage(status int, body string) string {
	detail := extractErrorText(body)
	switch status {
	case http.StatusUnauthorized:
		return "密钥无效或已过期，请检查是否复制完整（不要带 Bearer 前缀）"
	case http.StatusPaymentRequired:
		return "账户余额不足，请先到服务商后台充值"
	case http.StatusForbidden:
		return "没有访问权限：可能是 Key 没有该模型权限，或账号被限制"
	case http.StatusNotFound:
		return "接口地址或模型不存在：" + detail
	case http.StatusTooManyRequests:
		return "触发限流，请稍后再试（程序会自动退避重试）"
	default:
		if status >= 500 {
			return "服务端错误，稍后重试：" + detail
		}
		return detail
	}
}

func extractErrorText(body string) string {
	var v struct {
		Error struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal([]byte(body), &v) == nil {
		if v.Error.Message != "" {
			return v.Error.Message
		}
		if v.Message != "" {
			return v.Message
		}
	}
	s := strings.TrimSpace(body)
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	if s == "" {
		s = "（无返回内容）"
	}
	return s
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature *float64      `json:"temperature,omitempty"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	Stream      bool          `json:"stream"`
}

type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			Reasoning string `json:"reasoning_content"`
		} `json:"delta"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Chat 是给「架构导读」这类非字幕任务用的一次性问答：只取完整文本，不做行号对齐。
func (c *Client) Chat(ctx context.Context, system, user string) (string, error) {
	req := chatRequest{
		Model: c.Model,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		MaxTokens: 2000,
		Stream:    false,
	}
	if supportsTemperature(c.Model) {
		zero := 0.0
		req.Temperature = &zero
	}
	resp, err := c.post(ctx, req)
	if err != nil && isMaxTokensRejected(err) {
		req.MaxTokens = 0
		resp, err = c.post(ctx, req)
	}
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		return readStream(resp.Body)
	}
	return readWhole(resp.Body, true)
}

// Translate 请求一批代码的中文字幕。
// 第二个返回值是本批真正对齐成功的行数，供上层判断能否写缓存。
func (c *Client) Translate(ctx context.Context, lang, tone string, from int, lines []string) ([]SubLine, int, error) {
	req := c.buildRequest(lang, tone, from, lines)

	resp, err := c.post(ctx, req)
	if err != nil && isMaxTokensRejected(err) {
		// 部分模型的输出上限低于我们给的值，去掉 max_tokens 再试一次。
		req.MaxTokens = 0
		resp, err = c.post(ctx, req)
	}
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	var content string
	if strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		content, err = readStream(resp.Body)
	} else {
		content, err = readWhole(resp.Body, true)
	}
	if err != nil {
		return nil, 0, err
	}
	if strings.TrimSpace(content) == "" {
		return nil, 0, fmt.Errorf("模型返回了空内容，可能被内容策略拦截或输出被截断")
	}
	return Parse(content, from, len(lines))
}

func (c *Client) buildRequest(lang, tone string, from int, lines []string) chatRequest {
	req := chatRequest{
		Model: c.Model,
		Messages: []chatMessage{
			{Role: "system", Content: SystemPrompt(lang, tone)},
			{Role: "user", Content: UserPrompt(lang, from, lines)},
		},
		MaxTokens: 6000,
		Stream:    true,
	}
	if supportsTemperature(c.Model) {
		zero := 0.0
		req.Temperature = &zero
	}
	return req
}

// supportsTemperature：推理型模型（reasoner / o1 / o3 / thinking）不接受 temperature。
func supportsTemperature(model string) bool {
	m := strings.ToLower(model)
	for _, k := range []string{"reasoner", "o1", "o3", "-r1", "thinking", "qwq"} {
		if strings.Contains(m, k) {
			return false
		}
	}
	return true
}

func isMaxTokensRejected(err error) bool {
	ae, ok := err.(*APIError)
	if !ok || ae.StatusCode != http.StatusBadRequest {
		return false
	}
	low := strings.ToLower(ae.Message)
	return strings.Contains(low, "max_tokens") || strings.Contains(low, "max output")
}

// readStream 逐行解析 SSE，把 delta.content 累加成完整文本。
// 思考模型的 reasoning_content 会被忽略，只取正文。
func readStream(r io.Reader) (string, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var b strings.Builder
	truncated := false
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}
		var ch streamChunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			continue
		}
		if ch.Error != nil && ch.Error.Message != "" {
			return b.String(), fmt.Errorf("模型报错：%s", ch.Error.Message)
		}
		for _, choice := range ch.Choices {
			if choice.Delta.Content != "" {
				b.WriteString(choice.Delta.Content)
			}
			if choice.Message.Content != "" {
				b.WriteString(choice.Message.Content)
			}
			if choice.FinishReason == "length" {
				truncated = true
			}
		}
	}
	if err := sc.Err(); err != nil {
		return b.String(), fmt.Errorf("读取流式响应失败：%v", err)
	}
	if truncated {
		return b.String(), fmt.Errorf("模型输出被 max_tokens 上限截断，本批字幕不完整，请重试或改用输出更长的模型")
	}
	return b.String(), nil
}

// readWhole 解析非流式响应。strict 为真时把 finish_reason=length 当错误——
// 字幕要的是完整 JSON，截断必错；但「测试连接」只发 max_tokens=1，
// 截断是正常现象（Ping 传 false）。
func readWhole(r io.Reader, strict bool) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 8*1024*1024))
	if err != nil {
		return "", err
	}
	var v streamChunk
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", fmt.Errorf("无法解析接口返回：%v", err)
	}
	if v.Error != nil && v.Error.Message != "" {
		return "", fmt.Errorf("模型报错：%s", v.Error.Message)
	}
	var b strings.Builder
	truncated := false
	for _, choice := range v.Choices {
		if choice.Message.Content != "" {
			b.WriteString(choice.Message.Content)
		}
		if choice.FinishReason == "length" {
			truncated = true
		}
	}
	if truncated && strict {
		return b.String(), fmt.Errorf("模型输出被 max_tokens 上限截断，本批字幕不完整，请重试或改用输出更长的模型")
	}
	return b.String(), nil
}

// PingResult 是“测试连接”的结果，用于界面顶部那条绿色提示。
type PingResult struct {
	Model     string
	Latency   time.Duration
	ReplyText string
}

// Ping 发一个 max_tokens=1 的最小请求，同时验证密钥、地址、模型名三件事。
func (c *Client) Ping(ctx context.Context) (PingResult, error) {
	start := time.Now()
	req := chatRequest{
		Model:     c.Model,
		Messages:  []chatMessage{{Role: "user", Content: "hi"}},
		MaxTokens: 1,
		Stream:    false,
	}
	if supportsTemperature(c.Model) {
		zero := 0.0
		req.Temperature = &zero
	}
	resp, err := c.post(ctx, req)
	if err != nil {
		return PingResult{}, err
	}
	defer resp.Body.Close()

	text, err := readWhole(resp.Body, false)
	if err != nil {
		return PingResult{}, err
	}
	return PingResult{Model: c.Model, Latency: time.Since(start), ReplyText: text}, nil
}

// ListModels 调 /models 拉真实可用模型，失败时由调用方降级为手动输入。
func (c *Client) ListModels(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.modelsEndpoint(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, &APIError{StatusCode: resp.StatusCode, Message: friendlyMessage(resp.StatusCode, string(raw))}
	}

	var v struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(&v); err != nil {
		return nil, fmt.Errorf("模型列表格式无法识别：%v", err)
	}
	out := make([]string, 0, len(v.Data))
	for _, m := range v.Data {
		if m.ID != "" {
			out = append(out, m.ID)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("接口没有返回任何可用模型")
	}
	return out, nil
}
