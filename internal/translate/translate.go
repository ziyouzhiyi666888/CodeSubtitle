package translate

import (
	"context"
	"errors"
	"sync"
	"time"

	"codesubtitle/internal/llm"
)

// 分批参数：超过 Threshold 行才切块，每块 BatchSize 行，3 路并发。
// Threshold 与 BatchSize 取同值：61–80 行的文件若单批发出去，遇到风险行密集
// 的代码容易顶到 max_tokens，宁可多一次请求也不要把整文件拖进重试。
const (
	Threshold = 60
	BatchSize = 60
	Workers   = 3
)

// Batch 是一批待翻译的代码行，From/To 是原始文件里的行号（含两端）。
type Batch struct {
	Index int
	From  int
	To    int
	Lines []string
}

// Result 是一批的翻译结果。Err 非空时 Subs 不可用；
// Full 表示模型对这批每一行都给出了有效行号（哪怕是空字幕），
// 只有所有批次都 Full，才允许把整份结果写进缓存。
type Result struct {
	Batch Batch
	Subs  []llm.SubLine
	Full  bool
	// Missing 是本批里模型没有给出有效行号的行数，用来向用户交代“这批没对齐完”。
	Missing int
	Err     error
}

// Split 把整份代码切成批次。短文件不切，直接一批发走。
func Split(code []string, threshold, size int) []Batch {
	if threshold <= 0 {
		threshold = Threshold
	}
	if size <= 0 {
		size = BatchSize
	}
	if len(code) == 0 {
		return nil
	}
	if len(code) <= threshold {
		return []Batch{{Index: 0, From: 1, To: len(code), Lines: code}}
	}

	var out []Batch
	for start := 0; start < len(code); start += size {
		end := start + size
		if end > len(code) {
			end = len(code)
		}
		out = append(out, Batch{
			Index: len(out),
			From:  start + 1,
			To:    end,
			Lines: code[start:end],
		})
	}
	return out
}

// Run 并发执行全部批次，每完成一批立刻回调 emit。
// emit 由单个收集协程顺序调用，回调内部可以直接写 SSE，不需要再加锁。
func Run(ctx context.Context, cl *llm.Client, lang string, code []string, workers int, emit func(Result)) {
	batches := Split(code, Threshold, BatchSize)
	if len(batches) == 0 {
		return
	}
	if workers <= 0 {
		workers = Workers
	}

	jobs := make(chan Batch)
	results := make(chan Result, len(batches))

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for b := range jobs {
				results <- runOne(ctx, cl, lang, b)
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, b := range batches {
			select {
			case jobs <- b:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		close(results)
	}()

	for r := range results {
		emit(r)
	}
}

// runOne 负责单批翻译与重试。鉴权类错误不重试——重试一百次也是 401。
func runOne(ctx context.Context, cl *llm.Client, lang string, b Batch) Result {
	backoff := 2 * time.Second
	var lastErr error

	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return Result{Batch: b, Err: ctx.Err()}
			}
			backoff *= 2
		}

		subs, matched, err := cl.Translate(ctx, lang, b.From, b.Lines)
		if err == nil {
			missing := len(b.Lines) - matched
			if missing < 0 {
				missing = 0
			}
			return Result{Batch: b, Subs: subs, Full: missing == 0, Missing: missing}
		}
		lastErr = err

		var ae *llm.APIError
		if errors.As(err, &ae) {
			switch ae.StatusCode {
			case 400, 401, 402, 403, 404:
				return Result{Batch: b, Err: err}
			case 429:
				backoff = 5 * time.Second
			}
		}
		if ctx.Err() != nil {
			break
		}
	}
	if lastErr == nil {
		lastErr = errors.New("翻译失败：未知原因")
	}
	return Result{Batch: b, Err: lastErr}
}

// Apply 把一批结果按行号写进目标切片，越界自动忽略。
func Apply(dst []llm.SubLine, subs []llm.SubLine) {
	for _, s := range subs {
		i := s.Line - 1
		if i >= 0 && i < len(dst) {
			dst[i] = s
		}
	}
}
