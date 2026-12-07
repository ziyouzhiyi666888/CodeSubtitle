package arch

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

// File 是构建架构图所需的文件快照。
type File struct {
	Path  string
	Lines []string
}

// Node 是架构图上的一个节点，目录级。
type Node struct {
	ID    string   `json:"id"` // "." 表示根目录
	Name  string   `json:"name"`
	Files int      `json:"files"`
	Lines int      `json:"lines"`
	Entry bool     `json:"entry"`
	Deps  []string `json:"deps"`
	Paths []string `json:"paths"` // 该节点下的文件，最多 200 个，供前端点击打开
}

// Graph 是整个项目的架构图。Depth 不参与序列化，前端按行排布自己算。
type Graph struct {
	Nodes     []Node         `json:"nodes"`
	Entry     []string       `json:"entry"`
	Root      string         `json:"root"`
	Collapsed bool           `json:"collapsed"`
	Depth     map[string]int `json:"-"`
}

// maxDirNodes 超过这个数量就把目录收敛到一级，避免图糊成一团。
const maxDirNodes = 30

// maxPathsPerNode 每个节点最多回传的文件数。
const maxPathsPerNode = 200

var entryNames = map[string]bool{
	"main.go": true, "index.js": true, "index.ts": true, "main.js": true,
	"app.js": true, "app.ts": true, "app.py": true, "main.py": true,
	"manage.py": true, "Main.java": true, "Program.cs": true, "main.rs": true,
	"index.html": true,
}

// Build 从文件快照构建目录级架构图：节点=目录，边=文件之间的 import 依赖。
func Build(files []File) Graph {
	dirOf := func(p string) string {
		d := path.Dir(p)
		if d == "" {
			return "."
		}
		return d
	}

	// 1. 统计目录
	type dirStat struct {
		files int
		lines int
		entry bool
		paths []string
	}
	stats := map[string]*dirStat{}
	for _, f := range files {
		d := dirOf(f.Path)
		s := stats[d]
		if s == nil {
			s = &dirStat{}
			stats[d] = s
		}
		s.files++
		s.lines += len(f.Lines)
		if len(s.paths) < maxPathsPerNode {
			s.paths = append(s.paths, f.Path)
		}
		if entryNames[path.Base(f.Path)] && !s.entry {
			s.entry = true
		}
	}

	// 2. 目录太多就收敛到一级
	collapsed := len(stats) > maxDirNodes
	group := func(d string) string {
		if !collapsed || d == "." {
			return d
		}
		if i := strings.IndexByte(d, '/'); i > 0 {
			return d[:i]
		}
		return d
	}
	if collapsed {
		merged := map[string]*dirStat{}
		for d, s := range stats {
			g := group(d)
			m := merged[g]
			if m == nil {
				m = &dirStat{}
				merged[g] = m
			}
			m.files += s.files
			m.lines += s.lines
			m.entry = m.entry || s.entry
			for _, p := range s.paths {
				if len(m.paths) < maxPathsPerNode {
					m.paths = append(m.paths, p)
				}
			}
		}
		stats = merged
	}

	// 3. 建节点与依赖边
	nodes := make(map[string]*Node, len(stats))
	for d, s := range stats {
		name := d
		if d == "." {
			name = "项目根目录"
		} else if i := strings.LastIndexByte(d, '/'); i >= 0 {
			name = d[i+1:]
		}
		nodes[d] = &Node{
			ID: d, Name: name, Files: s.files, Lines: s.lines,
			Entry: s.entry, Deps: []string{}, Paths: s.paths,
		}
	}

	edges := map[string]map[string]bool{}
	addEdge := func(from, to string) {
		if from == to || to == "" || from == "" {
			return
		}
		if _, ok := nodes[to]; !ok {
			return
		}
		if edges[from] == nil {
			edges[from] = map[string]bool{}
		}
		if !edges[from][to] {
			edges[from][to] = true
			nodes[from].Deps = append(nodes[from].Deps, to)
		}
	}

	for _, f := range files {
		from := group(dirOf(f.Path))
		for _, imp := range importsOf(f) {
			if to := resolve(imp, dirOf(f.Path), nodes); to != "" {
				addEdge(from, group(to))
			}
		}
	}

	// 4. 依赖排序（从底层往上），并算层级
	ids := make([]string, 0, len(nodes))
	for id := range nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	depth := map[string]int{}
	for _, id := range ids {
		depth[id] = 0
	}
	for pass := 0; pass < len(ids); pass++ {
		changed := false
		for _, id := range ids {
			for _, dep := range nodes[id].Deps {
				if depth[dep]+1 > depth[id] {
					depth[id] = depth[dep] + 1
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}

	sort.Slice(ids, func(i, j int) bool {
		if depth[ids[i]] != depth[ids[j]] {
			return depth[ids[i]] < depth[ids[j]]
		}
		return ids[i] < ids[j]
	})

	out := Graph{Nodes: make([]Node, 0, len(ids)), Root: ".", Collapsed: collapsed, Depth: depth}
	for _, id := range ids {
		n := nodes[id]
		sort.Strings(n.Deps)
		sort.Strings(n.Paths)
		out.Nodes = append(out.Nodes, *n)
		if n.Entry {
			out.Entry = append(out.Entry, id)
		}
	}
	if _, ok := nodes["."]; ok && len(out.Entry) == 0 {
		out.Entry = append(out.Entry, ".")
	}
	return out
}

// importsOf 从代码里尽量抽出 import 目标。抽不到就返回空，不影响主流程。
func importsOf(f File) []string {
	ext := strings.ToLower(path.Ext(f.Path))
	var out []string
	inGoImportBlock := false

	for _, raw := range f.Lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#") {
			continue
		}
		switch ext {
		case ".go":
			if strings.HasPrefix(line, "import (") {
				inGoImportBlock = true
				continue
			}
			if inGoImportBlock && line == ")" {
				inGoImportBlock = false
				continue
			}
			if inGoImportBlock {
				if q := quoted(line); q != "" {
					out = append(out, q)
				}
				continue
			}
			if strings.HasPrefix(line, "import ") {
				if q := quoted(line); q != "" {
					out = append(out, q)
				}
			}
		case ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs":
			if i := strings.Index(line, "from "); i >= 0 {
				if q := quoted(line[i:]); q != "" {
					out = append(out, q)
				}
			} else if i := strings.Index(line, "require("); i >= 0 {
				if q := quoted(line[i:]); q != "" {
					out = append(out, q)
				}
			}
		case ".py":
			if strings.HasPrefix(line, "from ") {
				rest := strings.TrimPrefix(line, "from ")
				if i := strings.Index(rest, " import "); i > 0 {
					rest = rest[:i]
				}
				out = append(out, strings.TrimSpace(rest))
			} else if strings.HasPrefix(line, "import ") {
				rest := strings.TrimSpace(strings.TrimPrefix(line, "import "))
				for _, part := range strings.Split(rest, ",") {
					out = append(out, strings.TrimSpace(part))
				}
			}
		case ".java", ".kt", ".scala":
			if strings.HasPrefix(line, "import ") {
				rest := strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(line, "import ")), ";")
				out = append(out, rest)
			}
		}
	}
	return out
}

func quoted(s string) string {
	for _, q := range []byte{'"', '\'', '`'} {
		i := strings.IndexByte(s, q)
		if i < 0 {
			continue
		}
		if j := strings.IndexByte(s[i+1:], q); j >= 0 {
			return s[i+1 : i+1+j]
		}
	}
	return ""
}

// resolve 把 import 目标映射到真实存在的目录。
// 采用「后缀匹配」这种够用就好的启发式：不引 AST，也不解析 go.mod。
func resolve(imp, fromDir string, nodes map[string]*Node) string {
	imp = strings.TrimSpace(imp)
	if imp == "" {
		return ""
	}

	// 相对路径（JS/TS 常见）
	if strings.HasPrefix(imp, "./") || strings.HasPrefix(imp, "../") {
		p := path.Clean(path.Join(fromDir, imp))
		for d := p; d != "." && d != "/" && d != ""; d = path.Dir(d) {
			if _, ok := nodes[d]; ok {
				return d
			}
		}
		return ""
	}

	// Python/Java 的点分路径
	norm := strings.ReplaceAll(imp, ".", "/")
	norm = strings.ReplaceAll(norm, "::", "/")

	candidates := []string{imp, norm}
	for _, c := range candidates {
		if _, ok := nodes[c]; ok {
			return c
		}
	}
	// 后缀匹配：取最长能对上的目录后缀
	var best string
	for id := range nodes {
		if id == "." {
			continue
		}
		for _, c := range candidates {
			if c == id || strings.HasSuffix(id, "/"+c) || strings.HasSuffix(c, "/"+id) {
				if len(id) > len(best) {
					best = id
				}
			}
			// Go 常见：import 路径最后一段就是包名/目录名
			if base := path.Base(c); base != "" && base == path.Base(id) && len(base) > 2 {
				if len(id) > len(best) {
					best = id
				}
			}
		}
	}
	return best
}

// Labels 是 AI 生成的导读：每个节点一句话 + 推荐阅读顺序 + 一段总述。
type Labels struct {
	Intro string            `json:"intro"`
	Order []string          `json:"order"`
	Nodes map[string]string `json:"nodes"`
}

// LabelPrompt 让模型只做两件人擅长的事：给节点写人话标签、排一条阅读顺序。
func LabelPrompt(g Graph, files []File) (string, string) {
	system := `你是给非程序员讲代码的架构导读员。只输出 JSON，不要任何解释。
格式：{"intro":"两句话说明这个项目大概在做什么、从哪看起","order":["节点id",...],"nodes":{"节点id":"一句话职责"}}
要求：
- order 按“最适合初学者的阅读顺序”排，3 到 6 个节点，最多 8 个；第一个必须是入口或最底层依赖。
- nodes 给每个节点一句大白话，不超过 30 字；不要用“函数、句柄、回调、闭包”这类专业词，说人话。
- 只使用我给出的节点 id，不要编造。`

	var b strings.Builder
	fmt.Fprintf(&b, "项目共 %d 个文件，%d 个目录节点。\n", len(files), len(g.Nodes))
	b.WriteString("节点清单（id | 文件数 | 代表文件）：\n")
	for _, n := range g.Nodes {
		reps := n.Paths
		if len(reps) > 3 {
			reps = reps[:3]
		}
		fmt.Fprintf(&b, "- %s | %d | %s\n", n.ID, n.Files, strings.Join(reps, ", "))
	}
	if len(g.Entry) > 0 {
		fmt.Fprintf(&b, "入口候选：%s\n", strings.Join(g.Entry, ", "))
	}
	return system, b.String()
}

// ParseLabels 解析模型输出，容忍 markdown 代码块和前后废话。
func ParseLabels(raw string) (Labels, error) {
	var l Labels
	s := strings.TrimSpace(raw)
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			s = s[i : j+1]
		}
	}
	if err := json.Unmarshal([]byte(s), &l); err != nil {
		return Labels{}, fmt.Errorf("导读 JSON 解析失败：%w", err)
	}
	if l.Nodes == nil {
		l.Nodes = map[string]string{}
	}
	return l, nil
}
