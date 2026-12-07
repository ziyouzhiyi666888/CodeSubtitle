package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"codesubtitle/internal/arch"
	"codesubtitle/internal/llm"
)

// archOf 把会话快照转成架构图，并顺手算一个内容指纹（导读缓存键）。
func archOf(sess *Session) (arch.Graph, []arch.File, string) {
	entries := sess.All()
	files := make([]arch.File, 0, len(entries))
	h := sha256.New()
	for _, f := range entries {
		files = append(files, arch.File{Path: f.Path, Lines: f.Lines})
		h.Write([]byte(f.Path))
		h.Write([]byte{0})
		h.Write([]byte(f.Lang))
		h.Write([]byte{byte(len(f.Lines))})
	}
	g := arch.Build(files)
	return g, files, hex.EncodeToString(h.Sum(nil))[:24]
}

func (s *Server) handleArch(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodGet) {
		return
	}
	sess, ok := s.sessions.get(r.URL.Query().Get("pid"))
	if !ok {
		writeErr(w, http.StatusNotFound, "会话已过期，请重新导入")
		return
	}
	g, _, fp := archOf(sess)
	resp := map[string]interface{}{"graph": g}
	if l, ok := s.loadArchLabels(fp); ok {
		resp["labels"] = l
	}
	writeJSON(w, resp)
}

type archLabelsReq struct {
	PID string `json:"pid"`
}

func (s *Server) handleArchLabels(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodPost) {
		return
	}
	var req archLabelsReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	sess, ok := s.sessions.get(req.PID)
	if !ok {
		writeErr(w, http.StatusNotFound, "会话已过期，请重新导入")
		return
	}

	st := s.store.Get()
	if st.APIKey == "" || st.BaseURL == "" || st.Model == "" {
		writeErr(w, http.StatusBadRequest, "还没有配置 API 密钥，请先点右上角「API 密钥设置」")
		return
	}

	g, files, fp := archOf(sess)
	// 有缓存就直接用：同一份代码的导读不该重复花钱。
	if l, ok := s.loadArchLabels(fp); ok {
		writeJSON(w, l)
		return
	}

	system, user := arch.LabelPrompt(g, files)
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	raw, err := llm.New(st.BaseURL, st.APIKey, st.Model).Chat(ctx, system, user)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "导读生成失败："+err.Error())
		return
	}
	labels, err := arch.ParseLabels(raw)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "导读解析失败："+err.Error())
		return
	}
	s.saveArchLabels(fp, labels)
	writeJSON(w, labels)
}

func (s *Server) archLabelPath(fp string) string {
	return filepath.Join(s.cache.Dir(), "arch-"+strings.ReplaceAll(fp, "/", "_")+".json")
}

func (s *Server) loadArchLabels(fp string) (arch.Labels, bool) {
	data, err := os.ReadFile(s.archLabelPath(fp))
	if err != nil {
		return arch.Labels{}, false
	}
	var l arch.Labels
	if json.Unmarshal(data, &l) != nil {
		return arch.Labels{}, false
	}
	return l, true
}

func (s *Server) saveArchLabels(fp string, l arch.Labels) {
	data, err := json.Marshal(l)
	if err != nil {
		return
	}
	_ = os.WriteFile(s.archLabelPath(fp), data, 0o600)
}
