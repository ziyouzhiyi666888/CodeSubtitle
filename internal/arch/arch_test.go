package arch

import (
	"strings"
	"testing"
)

func nodeByID(g Graph, id string) *Node {
	for i := range g.Nodes {
		if g.Nodes[i].ID == id {
			return &g.Nodes[i]
		}
	}
	return nil
}

func TestBuildGroupsByDirAndFindsImports(t *testing.T) {
	files := []File{
		{Path: "main.go", Lines: []string{"package main", `import "example.com/m/internal/store"`, "func main() {}"}},
		{Path: "internal/store/store.go", Lines: []string{"package store"}},
		{Path: "internal/store/a.go", Lines: []string{"package store"}},
		{Path: "internal/web/h.go", Lines: []string{"package web", `import "example.com/m/internal/store"`}},
	}
	g := Build(files)

	store := nodeByID(g, "internal/store")
	if store == nil {
		t.Fatalf("应生成 internal/store 节点，实际节点：%+v", g.Nodes)
	}
	if store.Files != 2 {
		t.Errorf("internal/store 应聚合 2 个文件，实际 %d", store.Files)
	}
	if len(store.Paths) != 2 {
		t.Errorf("internal/store 应带 2 条可打开路径，实际 %v", store.Paths)
	}

	root := nodeByID(g, ".")
	if root == nil {
		t.Fatal("应存在根目录节点")
	}
	found := false
	for _, d := range root.Deps {
		if d == "internal/store" {
			found = true
		}
	}
	if !found {
		t.Errorf("根目录应依赖 internal/store，实际 deps=%v", root.Deps)
	}
	if !root.Entry {
		t.Error("根目录含 main.go，应标记为入口")
	}
	if len(g.Entry) == 0 {
		t.Error("Graph.Entry 不应为空")
	}
}

func TestBuildCollapsesHugeTree(t *testing.T) {
	var files []File
	for i := 0; i < maxDirNodes+10; i++ {
		dir := "pkg/d" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		files = append(files, File{Path: dir + "/x.go", Lines: []string{"package x"}})
	}
	g := Build(files)
	if !g.Collapsed {
		t.Error("目录数超过上限时应标记 Collapsed")
	}
	for _, n := range g.Nodes {
		if strings.Count(n.ID, "/") > 1 {
			t.Errorf("收敛后不应出现三级以上目录：%s", n.ID)
		}
	}
}

func TestParseLabelsStripsFences(t *testing.T) {
	raw := "```json\n{\"intro\":\"先看入口\",\"order\":[\".\"],\"nodes\":{\".\":\"程序的家\"}}\n```"
	l, err := ParseLabels(raw)
	if err != nil {
		t.Fatalf("应能容错解析，实际报错：%v", err)
	}
	if l.Intro != "先看入口" {
		t.Errorf("intro 解析错误：%q", l.Intro)
	}
	if l.Nodes["."] != "程序的家" {
		t.Errorf("nodes 解析错误：%v", l.Nodes)
	}
	if len(l.Order) != 1 || l.Order[0] != "." {
		t.Errorf("order 解析错误：%v", l.Order)
	}
}

func TestLabelPromptMentionsForbiddenWords(t *testing.T) {
	g := Build([]File{{Path: "main.go", Lines: []string{"package main"}}})
	sys, user := LabelPrompt(g, nil)
	if !strings.Contains(sys, "函数") || !strings.Contains(sys, "大白话") {
		t.Error("导读提示词应明确要求大白话并禁术语")
	}
	if !strings.Contains(user, "节点") {
		t.Error("user 提示词应包含待标注的节点列表")
	}
}
