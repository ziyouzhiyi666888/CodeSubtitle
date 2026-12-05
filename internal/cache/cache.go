package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"codesubtitle/internal/llm"
)

// DirName 是需求里指定的缓存目录名。
const DirName = ".codesubtitle_cache"

// entry 是磁盘上的缓存结构。保留 model 与 prompt_version 便于事后排查，
// 真正的有效性判断靠 key 本身。
type entry struct {
	Key         string        `json:"key"`
	Model       string        `json:"model"`
	PromptVer   string        `json:"prompt_version"`
	Path        string        `json:"path"`
	CreatedAt   time.Time     `json:"created_at"`
	Lines       []llm.SubLine `json:"lines"`
}

// Cache 是本地哈希缓存。文件内容没变，就不会再花一分钱 Token。
type Cache struct {
	dir string
}

// New 依次尝试“程序同级目录 / .codesubtitle_cache”（需求指定）、
// 配置目录下的 cache、临时目录，取第一个真正可写的。
func New(preferredDir, fallbackDir string) *Cache {
	candidates := []string{
		filepath.Join(preferredDir, DirName),
		filepath.Join(fallbackDir, "cache"),
		filepath.Join(os.TempDir(), "CodeSubtitleCache"),
	}
	for _, dir := range candidates {
		if !writable(dir) {
			continue
		}
		return &Cache{dir: dir}
	}
	return &Cache{dir: filepath.Join(os.TempDir(), "CodeSubtitleCache")}
}

func writable(dir string) bool {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	probe := filepath.Join(dir, ".probe")
	if err := os.WriteFile(probe, []byte("1"), 0o600); err != nil {
		return false
	}
	_ = os.Remove(probe)
	return true
}

// Dir 返回实际生效的缓存目录，界面上要显示给用户看。
func (c *Cache) Dir() string { return c.dir }

// Key 由「文件内容 + 模型 + 提示词版本」共同决定。
// 加上模型与提示词版本，换模型或改提示词都会自动重新翻译，不会串用旧结果。
func (c *Cache) Key(model, content string) string {
	h := sha256.New()
	h.Write([]byte(content))
	h.Write([]byte{0})
	h.Write([]byte(model))
	h.Write([]byte{0})
	h.Write([]byte(llm.PromptVersion))
	return hex.EncodeToString(h.Sum(nil))
}

// Load 读取缓存；不存在、损坏、格式变了一律当作未命中。
func (c *Cache) Load(key string, wantLines int) ([]llm.SubLine, bool) {
	raw, err := os.ReadFile(filepath.Join(c.dir, key+".json"))
	if err != nil {
		return nil, false
	}
	var e entry
	if json.Unmarshal(raw, &e) != nil {
		return nil, false
	}
	if e.Key != key || e.PromptVer != llm.PromptVersion || len(e.Lines) != wantLines {
		return nil, false
	}
	return e.Lines, true
}

// Save 写入缓存。写失败不算致命问题，只是下次会重新花钱翻译。
func (c *Cache) Save(key, model, path string, subs []llm.SubLine) error {
	e := entry{
		Key:       key,
		Model:     model,
		PromptVer: llm.PromptVersion,
		Path:      path,
		CreatedAt: time.Now(),
		Lines:     subs,
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	tmp := filepath.Join(c.dir, key+".tmp")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(c.dir, key+".json"))
}

// Prune 清理超过 maxAge 的缓存文件，避免目录无限膨胀。
func (c *Cache) Prune(maxAge time.Duration) {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	deadline := time.Now().Add(-maxAge)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(deadline) {
			continue
		}
		_ = os.Remove(filepath.Join(c.dir, e.Name()))
	}
}
