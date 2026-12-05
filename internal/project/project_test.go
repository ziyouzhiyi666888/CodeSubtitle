package project

import "testing"

func TestCleanRelPathBlocksTraversal(t *testing.T) {
	bad := []string{"", "../etc/passwd", "a/../../b", "/abs/path", `C:\Windows\x.go`, "a/b:c"}
	for _, in := range bad {
		if _, ok := CleanRelPath(in); ok {
			t.Errorf("应当拒绝非法路径: %q", in)
		}
	}
	good := map[string]string{
		"./src/main.go":   "src/main.go",
		`src\win\a.bat`:   "src/win/a.bat",
		"  demo.py  ":     "demo.py",
		"a//b//c.js":      "a/b/c.js",
	}
	for in, want := range good {
		got, ok := CleanRelPath(in)
		if !ok {
			t.Errorf("应当接受: %q", in)
			continue
		}
		if got != want {
			t.Errorf("CleanRelPath(%q)=%q，期望 %q", in, got, want)
		}
	}
}

func TestSkipRules(t *testing.T) {
	if !SkipDir("node_modules") || !SkipDir(".git") {
		t.Error("应跳过 node_modules 与 .git")
	}
	if SkipDir("src") {
		t.Error("不应跳过普通源码目录")
	}
	if !SkipFile("a.exe", 1024) || !SkipFile("pic.png", 1024) {
		t.Error("应跳过 exe 与图片")
	}
	if SkipFile("main.go", 1024) {
		t.Error("不应跳过 .go 文件")
	}
	if !SkipFile("huge.go", MaxFileSize+1) {
		t.Error("超大文件应跳过")
	}
}

func TestLooksBinary(t *testing.T) {
	if LooksBinary([]byte("package main\n")) {
		t.Error("纯文本不应判定为二进制")
	}
	if !LooksBinary([]byte{0x00, 0x01, 0x02}) {
		t.Error("含 NUL 字节应判定为二进制")
	}
}

func TestBuildTreeNesting(t *testing.T) {
	tree := BuildTree(map[string]int64{
		"main.go":          10,
		"src/app.go":       20,
		"src/web/page.js":  30,
	})
	if len(tree) != 2 {
		t.Fatalf("根节点应为 2 个（main.go + src），实际 %d", len(tree))
	}
	// 目录排在文件前面
	if !tree[0].Dir || tree[0].Name != "src" {
		t.Fatalf("第一个节点应为 src 目录，实际 %+v", tree[0])
	}
	if len(tree[0].Children) != 2 {
		t.Fatalf("src 下应有 2 个子节点，实际 %d", len(tree[0].Children))
	}
	if tree[1].Name != "main.go" || tree[1].Size != 10 {
		t.Fatalf("根文件节点不对: %+v", tree[1])
	}
}

func TestLanguageOf(t *testing.T) {
	cases := map[string]string{
		"a.go": "go", "b.PY": "python", "c.ts": "typescript", "d.sh": "bash", "e.unknown": "text",
	}
	for in, want := range cases {
		if got := LanguageOf(in); got != want {
			t.Errorf("LanguageOf(%q)=%q，期望 %q", in, got, want)
		}
	}
}
