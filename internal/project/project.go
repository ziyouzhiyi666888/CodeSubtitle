package project

import (
	"path"
	"sort"
	"strings"
)

// MaxFileSize 单个文件的上限。代码文件极少超过 512KB，
// 超过的多半是打包产物或数据文件，翻它既慢又没意义。
const MaxFileSize = 512 * 1024

// Node 是前端文件树的一个节点。
type Node struct {
	Name     string  `json:"name"`
	Path     string  `json:"path"`
	Dir      bool    `json:"dir"`
	Size     int64   `json:"size"`
	Children []*Node `json:"children,omitempty"`
}

var skipDirs = map[string]struct{}{
	".git": {}, ".svn": {}, ".hg": {}, ".idea": {}, ".vscode": {},
	"node_modules": {}, "__pycache__": {}, ".pytest_cache": {}, ".mypy_cache": {},
	"dist": {}, "build": {}, "target": {}, "out": {}, "bin": {}, "obj": {},
	"vendor": {}, ".next": {}, ".nuxt": {}, ".svelte-kit": {},
	"venv": {}, ".venv": {}, "env": {}, ".tox": {},
	"coverage": {}, ".cache": {}, ".codesubtitle_cache": {},
	".gradle": {}, ".mvn": {}, "Pods": {}, "DerivedData": {},
}

var skipExt = map[string]struct{}{
	// 二进制 / 归档
	".exe": {}, ".dll": {}, ".so": {}, ".dylib": {}, ".a": {}, ".lib": {}, ".o": {}, ".obj": {},
	".class": {}, ".jar": {}, ".war": {}, ".pyc": {}, ".pyo": {}, ".wasm": {},
	".zip": {}, ".rar": {}, ".7z": {}, ".gz": {}, ".tar": {}, ".bz2": {}, ".xz": {},
	// 图片 / 音视频 / 字体
	".png": {}, ".jpg": {}, ".jpeg": {}, ".gif": {}, ".bmp": {}, ".ico": {}, ".webp": {}, ".svg": {},
	".mp3": {}, ".wav": {}, ".flac": {}, ".mp4": {}, ".mov": {}, ".avi": {}, ".mkv": {},
	".ttf": {}, ".otf": {}, ".woff": {}, ".woff2": {}, ".eot": {},
	// 文档 / 数据
	".pdf": {}, ".doc": {}, ".docx": {}, ".xls": {}, ".xlsx": {}, ".ppt": {}, ".pptx": {},
	".db": {}, ".sqlite": {}, ".sqlite3": {}, ".mdb": {}, ".parquet": {}, ".bin": {},
	".lock": {}, ".map": {},
}

// SkipDir 判断目录是否应当整体忽略。
func SkipDir(name string) bool {
	_, ok := skipDirs[name]
	return ok
}

// SkipFile 按扩展名与体积判断是否忽略。
func SkipFile(name string, size int64) bool {
	if size > MaxFileSize {
		return true
	}
	_, ok := skipExt[strings.ToLower(path.Ext(name))]
	return ok
}

// LooksBinary 用 NUL 字节和控制字符比例做二进制嗅探。
func LooksBinary(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	limit := len(data)
	if limit > 8192 {
		limit = 8192
	}
	ctrl := 0
	for i := 0; i < limit; i++ {
		b := data[i]
		if b == 0 {
			return true
		}
		if b < 0x09 || (b > 0x0d && b < 0x20) {
			ctrl++
		}
	}
	return ctrl*100/limit > 10
}

// CleanRelPath 把浏览器传来的相对路径规范化，并挡掉路径穿越。
func CleanRelPath(raw string) (string, bool) {
	p := strings.ReplaceAll(raw, "\\", "/")
	p = strings.TrimSpace(p)
	if p == "" {
		return "", false
	}
	// 绝对路径与盘符一律拒绝：浏览器上传的只可能是相对路径，
	// 出现这两种形态要么是构造攻击，要么是浏览器实现异常。
	if strings.HasPrefix(p, "/") {
		return "", false
	}
	if len(p) >= 2 && p[1] == ':' {
		return "", false
	}
	p = strings.TrimPrefix(p, "./")
	if strings.ContainsAny(p, ":*?\"<>|") {
		return "", false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", false
		}
	}
	return path.Clean(p), true
}

// BuildTree 把扁平的 “路径 → 大小” 组装成前端可直接渲染的有序树。
func BuildTree(files map[string]int64) []*Node {
	root := &treeNode{children: map[string]*treeNode{}, files: map[string]int64{}}
	for p, size := range files {
		segs := strings.Split(p, "/")
		cur := root
		for i := 0; i < len(segs)-1; i++ {
			next, ok := cur.children[segs[i]]
			if !ok {
				next = &treeNode{children: map[string]*treeNode{}, files: map[string]int64{}}
				cur.children[segs[i]] = next
			}
			cur = next
		}
		cur.files[segs[len(segs)-1]] = size
	}
	return convert(root, "")
}

type treeNode struct {
	children map[string]*treeNode
	files    map[string]int64
}

func convert(n *treeNode, prefix string) []*Node {
	out := make([]*Node, 0, len(n.children)+len(n.files))

	dirNames := make([]string, 0, len(n.children))
	for name := range n.children {
		dirNames = append(dirNames, name)
	}
	sort.Strings(dirNames)
	for _, name := range dirNames {
		p := name
		if prefix != "" {
			p = prefix + "/" + name
		}
		out = append(out, &Node{
			Name:     name,
			Path:     p,
			Dir:      true,
			Children: convert(n.children[name], p),
		})
	}

	fileNames := make([]string, 0, len(n.files))
	for name := range n.files {
		fileNames = append(fileNames, name)
	}
	sort.Strings(fileNames)
	for _, name := range fileNames {
		p := name
		if prefix != "" {
			p = prefix + "/" + name
		}
		out = append(out, &Node{Name: name, Path: p, Dir: false, Size: n.files[name]})
	}
	return out
}

var langByExt = map[string]string{
	".go": "go", ".py": "python", ".js": "javascript", ".mjs": "javascript", ".cjs": "javascript",
	".jsx": "javascript", ".ts": "typescript", ".tsx": "typescript", ".java": "java",
	".c": "c", ".h": "c", ".cpp": "cpp", ".cc": "cpp", ".cxx": "cpp", ".hpp": "cpp",
	".sh": "bash", ".bash": "bash", ".zsh": "bash", ".bat": "bat", ".cmd": "bat",
	".ps1": "powershell", ".rs": "rust", ".rb": "ruby", ".php": "php", ".cs": "csharp",
	".kt": "kotlin", ".swift": "swift", ".sql": "sql", ".json": "json", ".yaml": "yaml",
	".yml": "yaml", ".html": "html", ".htm": "html", ".css": "css", ".scss": "css",
	".vue": "vue", ".lua": "lua", ".toml": "toml", ".ini": "ini", ".md": "markdown",
}

// LanguageOf 依据扩展名给出语言标识，用于提示词与前端高亮。
func LanguageOf(p string) string {
	if l, ok := langByExt[strings.ToLower(path.Ext(p))]; ok {
		return l
	}
	return "text"
}
