package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Provider 是一个预设服务商：选它就把接口地址和模型列表一起填好。
type Provider struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	BaseURL string   `json:"base_url"`
	Models  []string `json:"models"`
	Hint    string   `json:"hint"`
}

// Providers 返回界面下拉框里的预设项。只放稳定存在的模型名，
// 其余靠 /api/models 现场拉取，避免模型改名后这里变成死数据。
func Providers() []Provider {
	return []Provider{
		{
			ID:      "deepseek",
			Name:    "DeepSeek",
			BaseURL: "https://api.deepseek.com",
			Models:  []string{"deepseek-chat", "deepseek-reasoner"},
			Hint:    "密钥以 sk- 开头。deepseek-chat 最稳、最便宜，适合逐行字幕。",
		},
		{
			ID:      "qwen",
			Name:    "通义千问 Qwen（国内站）",
			BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
			Models:  []string{"qwen-plus", "qwen-max", "qwen-turbo", "qwen2.5-coder-32b-instruct"},
			Hint:    "必须走 compatible-mode 兼容地址；国内站 Key 与国际站不通用。",
		},
		{
			ID:      "qwen-intl",
			Name:    "通义千问 Qwen（国际站）",
			BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1",
			Models:  []string{"qwen-plus", "qwen-max", "qwen-turbo"},
			Hint:    "国际站账号请用这个域名，填国内站地址会 401。",
		},
		{
			ID:      "custom",
			Name:    "自定义 / 任意 OpenAI 兼容接口",
			BaseURL: "",
			Models:  nil,
			Hint:    "可填本地 Ollama：http://localhost:11434/v1，模型填 qwen2.5-coder。",
		},
	}
}

// FindProvider 按 id 找预设。
func FindProvider(id string) (Provider, bool) {
	for _, p := range Providers() {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// Settings 是持久化到磁盘的全部配置。
type Settings struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Model    string `json:"model"`
	APIKey   string `json:"api_key"`
	Tone     string `json:"tone"` // plain=大白话（默认） / tech=专业
}

// Store 负责配置文件的读写，并发安全。
type Store struct {
	mu   sync.RWMutex
	dir  string
	path string
	s    Settings
}

// NewStore 依次尝试 %LOCALAPPDATA%\CodeSubtitle、程序同级目录、临时目录，
// 取第一个真正可写的。找不到可写目录时返回错误（此时也无法做缓存，属于致命错误）。
func NewStore() (*Store, error) {
	var candidates []string
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		candidates = append(candidates, filepath.Join(v, "CodeSubtitle"))
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Dir(exe))
	}
	candidates = append(candidates, filepath.Join(os.TempDir(), "CodeSubtitle"))

	var lastErr error
	for _, dir := range candidates {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			lastErr = err
			continue
		}
		probe := filepath.Join(dir, ".write-probe")
		if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
			lastErr = err
			continue
		}
		_ = os.Remove(probe)
		st := &Store{dir: dir, path: filepath.Join(dir, "config.json")}
		st.load()
		return st, nil
	}
	return nil, lastErr
}

// Dir 返回配置文件所在目录，缓存目录回退时要用。
func (st *Store) Dir() string { return st.dir }

func (st *Store) load() {
	data, err := os.ReadFile(st.path)
	if err != nil {
		return
	}
	var s Settings
	if json.Unmarshal(data, &s) == nil {
		s.APIKey = NormalizeKey(s.APIKey)
		s.Tone = NormalizeTone(s.Tone)
		st.s = s
	}
}

// Get 返回配置副本，调用方随便改不会影响内部状态。
func (st *Store) Get() Settings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.s
}

// Save 归一化后落盘。传入 APIKey 为空表示“保持原密钥不变”，
// 这样前端只回显掩码也不会把密钥洗掉。
func (st *Store) Save(ns Settings) error {
	st.mu.Lock()
	defer st.mu.Unlock()

	ns.APIKey = NormalizeKey(ns.APIKey)
	if ns.APIKey == "" {
		ns.APIKey = st.s.APIKey
	}
	ns.BaseURL = strings.TrimRight(strings.TrimSpace(ns.BaseURL), "/")
	ns.Model = strings.TrimSpace(ns.Model)
	ns.Provider = strings.TrimSpace(ns.Provider)
	ns.Tone = NormalizeTone(ns.Tone)

	data, err := json.MarshalIndent(ns, "", "  ")
	if err != nil {
		return err
	}
	// 先写临时文件再改名：写到一半断电/被杀，也不会把原配置截断成半个文件。
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, st.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	st.s = ns
	return nil
}

// Configured 判断是否具备调用模型的最小条件。
func (st *Store) Configured() bool {
	s := st.Get()
	return s.APIKey != "" && s.BaseURL != "" && s.Model != ""
}

// MaskKey 只回显尾部，明文永远不出后端。
func MaskKey(k string) string {
	if k == "" {
		return ""
	}
	if len(k) <= 8 {
		return "••••••••"
	}
	return "••••••••" + k[len(k)-4:]
}

// NormalizeKey 清洗用户粘贴的密钥：去空白、去换行、去误粘的 Bearer 前缀。
func NormalizeKey(k string) string {
	k = strings.TrimSpace(k)
	k = strings.ReplaceAll(k, "\r", "")
	k = strings.ReplaceAll(k, "\n", "")
	k = strings.TrimSpace(k)
	if len(k) >= 7 && strings.EqualFold(k[:7], "bearer ") {
		k = strings.TrimSpace(k[7:])
	}
	// 也常见 “export API_KEY=sk-xxx” 整行粘进来，先把 export 去掉。
	if len(k) >= 7 && strings.EqualFold(k[:7], "export ") {
		k = strings.TrimSpace(k[7:])
	}
	// 用户常把整行导出的 “API_KEY=sk-xxx” 一起粘进来。
	// 只在等号左边是合法环境变量名（字母数字下划线）时才剥前缀，
	// 免得把 base64/JWT 风格密钥自带的 = 当成赋值号截断。
	if i := strings.IndexByte(k, '='); i > 0 && i <= 32 && isEnvName(k[:i]) {
		rest := strings.Trim(strings.TrimSpace(k[i+1:]), `"'`)
		// 值必须以字母或数字开头：base64/JWT 风格的密钥常带 ==、+/ 等填充字符，
		// 一旦把这种 = 当赋值号剥掉，密钥就被截断了。
		if len(rest) >= 8 && isKeyStart(rest[0]) {
			k = rest
		}
	}
	return strings.Trim(k, `"'`)
}

func isEnvName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

func isKeyStart(c byte) bool {
	return c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

// NormalizeTone 把字幕风格收敛成两个合法档位，默认大白话。
func NormalizeTone(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), "tech") {
		return "tech"
	}
	return "plain"
}
