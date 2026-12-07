package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"codesubtitle/internal/cache"
	"codesubtitle/internal/config"
	"codesubtitle/internal/llm"
	"codesubtitle/internal/project"
	"codesubtitle/internal/translate"
)

const (
	maxUploadFiles = 2000
	maxUploadBytes = 60 << 20 // 60MB，够放一个中型项目，也不会把内存撑爆
)

/* ---------------- 通用小工具 ---------------- */

func allowMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	writeErr(w, http.StatusMethodNotAllowed, "不支持的请求方法")
	return false
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

/* ---------------- 状态与配置 ---------------- */

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodGet) {
		return
	}
	st := s.store.Get()
	writeJSON(w, map[string]interface{}{
		"configured": s.store.Configured(),
		"settings": map[string]string{
			"provider":   st.Provider,
			"base_url":   st.BaseURL,
			"model":      st.Model,
			"key_masked": config.MaskKey(st.APIKey),
			"tone":       st.Tone,
		},
		"providers": config.Providers(),
		"cache_dir": s.cache.Dir(),
		"version":   Version,
	})
}

type configReq struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Model    string `json:"model"`
	APIKey   string `json:"api_key"`
	Tone     string `json:"tone"`
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodPost) {
		return
	}
	var req configReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if strings.TrimSpace(req.BaseURL) == "" {
		writeErr(w, http.StatusBadRequest, "接口地址不能为空")
		return
	}
	if !validBaseURL(req.BaseURL) {
		writeErr(w, http.StatusBadRequest, "接口地址必须是 http:// 或 https:// 开头的完整地址")
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		writeErr(w, http.StatusBadRequest, "模型名不能为空")
		return
	}

	err := s.store.Save(config.Settings{
		Provider: req.Provider,
		BaseURL:  req.BaseURL,
		Model:    req.Model,
		APIKey:   req.APIKey,
		Tone:     req.Tone,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true})
}

// validBaseURL 只接受 http/https 的完整地址，挡住 file:// 之类的怪东西。
func validBaseURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Host != ""
}

// resolve 用请求里的临时参数覆盖已保存配置；api_key 为空时沿用已保存的。
func (s *Server) resolve(req configReq) config.Settings {
	st := s.store.Get()
	if req.BaseURL != "" {
		st.BaseURL = strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	}
	if req.Model != "" {
		st.Model = strings.TrimSpace(req.Model)
	}
	if k := config.NormalizeKey(req.APIKey); k != "" {
		st.APIKey = k
	}
	return st
}

func (s *Server) handleTest(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodPost) {
		return
	}
	var req configReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	st := s.resolve(req)
	if st.APIKey == "" {
		writeJSON(w, map[string]interface{}{"ok": false, "message": "还没有填写 API Key"})
		return
	}
	if st.BaseURL == "" || st.Model == "" {
		writeJSON(w, map[string]interface{}{"ok": false, "message": "接口地址和模型名都要填写"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	res, err := llm.New(st.BaseURL, st.APIKey, st.Model).Ping(ctx)
	if err != nil {
		writeJSON(w, map[string]interface{}{"ok": false, "message": err.Error()})
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok":         true,
		"latency_ms": res.Latency.Milliseconds(),
		"model":      res.Model,
	})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodPost) {
		return
	}
	var req configReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	st := s.resolve(req)
	if st.APIKey == "" || st.BaseURL == "" {
		writeErr(w, http.StatusBadRequest, "先填密钥和接口地址")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	models, err := llm.New(st.BaseURL, st.APIKey, st.Model).ListModels(ctx)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, map[string]interface{}{"models": models})
}

/* ---------------- 导入 ---------------- */

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodPost) {
		return
	}

	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "上传格式不正确")
		return
	}

	files := make(map[string][]byte)
	skipped := 0
	var totalBytes int64

	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, "读取上传内容失败："+err.Error())
			return
		}
		if part.FormName() != "file" {
			_, _ = io.Copy(io.Discard, part)
			_ = part.Close()
			continue
		}

		rawName := part.FileName()
		if decoded, derr := url.PathUnescape(rawName); derr == nil {
			rawName = decoded
		}
		rel, ok := project.CleanRelPath(rawName)
		if !ok || hasSkippedDir(rel) {
			skipped++
			_, _ = io.Copy(io.Discard, part)
			_ = part.Close()
			continue
		}

		data, rerr := io.ReadAll(io.LimitReader(part, project.MaxFileSize+1))
		_ = part.Close()
		if rerr != nil || int64(len(data)) > project.MaxFileSize {
			skipped++
			continue
		}
		if project.SkipFile(rel, int64(len(data))) || project.LooksBinary(data) {
			skipped++
			continue
		}

		totalBytes += int64(len(data))
		if totalBytes > maxUploadBytes || len(files) >= maxUploadFiles {
			skipped++
			continue
		}
		files[rel] = data
	}

	if len(files) == 0 {
		writeJSON(w, map[string]interface{}{
			"pid": "", "tree": []interface{}{}, "file_count": 0,
			"skipped": skipped, "first_path": "",
		})
		return
	}

	sess := &Session{
		ID:      randomID(8),
		Files:   make(map[string]*FileEntry, len(files)),
		Created: time.Now(),
	}
	sizes := make(map[string]int64, len(files))
	for rel, data := range files {
		lines := splitLines(string(data))
		sess.Files[rel] = &FileEntry{
			Path:  rel,
			Lang:  project.LanguageOf(rel),
			Size:  int64(len(data)),
			Lines: lines,
		}
		sess.Order = append(sess.Order, rel)
		sizes[rel] = int64(len(data))
	}
	// 让“自动打开第一个文件”落在根目录、名字靠前的文件上。
	sortPaths(sess.Order)
	sess.Tree = project.BuildTree(sizes)

	// 只留最近几次导入：旧快照前端已经用不上了，留着白占内存。
	s.sessions.addTrimmed(sess, MaxSessions)

	writeJSON(w, map[string]interface{}{
		"pid":        sess.ID,
		"tree":       sess.Tree,
		"file_count": len(sess.Files),
		"skipped":    skipped,
		"first_path": sess.FirstPath(),
	})
}

func hasSkippedDir(rel string) bool {
	segs := strings.Split(rel, "/")
	for i := 0; i < len(segs)-1; i++ {
		if project.SkipDir(segs[i]) {
			return true
		}
	}
	return false
}

/* ---------------- 读文件 ---------------- */

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodGet) {
		return
	}
	q := r.URL.Query()
	sess, ok := s.sessions.get(q.Get("pid"))
	if !ok {
		writeErr(w, http.StatusNotFound, "会话已过期，请重新导入")
		return
	}
	fe, ok := sess.File(q.Get("path"))
	if !ok {
		writeErr(w, http.StatusNotFound, "文件不存在")
		return
	}

	content := strings.Join(fe.Lines, "\n")
	st0 := s.store.Get()
	key := s.cache.Key(st0.Model, st0.BaseURL, fe.Lang, st0.Tone, content)

	resp := map[string]interface{}{
		"path":     fe.Path,
		"language": fe.Lang,
		"code":     fe.Lines,
		"lines":    len(fe.Lines),
		"cached":   false,
	}
	if subs, hit := s.cache.Load(key, len(fe.Lines)); hit {
		resp["cached"] = true
		resp["subs"] = subs
	}
	writeJSON(w, resp)
}

/* ---------------- 翻译（SSE） ---------------- */

func (s *Server) handleTranslate(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodGet) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "当前环境不支持流式输出", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	// 所有写操作都过同一把锁：批次事件和心跳可能来自不同协程，
	// 交错写入会把 SSE 帧写坏。
	var (
		writeMu sync.Mutex
		closed  bool
	)
	send := func(event string, v interface{}) bool {
		data, err := json.Marshal(v)
		if err != nil {
			return false
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if closed {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	// 心跳：每 20 秒一个 SSE 注释帧，防止安全软件/代理把空闲连接掐掉。
	stopPing := make(chan struct{})
	pingDone := make(chan struct{})
	go func() {
		defer close(pingDone)
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				writeMu.Lock()
				if !closed {
					if _, err := io.WriteString(w, ": ping\n\n"); err == nil {
						flusher.Flush()
					}
				}
				writeMu.Unlock()
			case <-stopPing:
				return
			}
		}
	}()
	defer func() {
		writeMu.Lock()
		closed = true
		writeMu.Unlock()
		close(stopPing)
		<-pingDone
	}()

	q := r.URL.Query()
	force := q.Get("force") == "1"

	sess, ok := s.sessions.get(q.Get("pid"))
	if !ok {
		// 不发 fail（from/to 都是 0 的失败提示只会让人以为能重试），
		// 单独给 expired，前端据此清掉 pid 并提示重新导入。
		send("done", map[string]interface{}{"cached": false, "saved": false, "expired": true})
		return
	}
	fe, ok := sess.File(q.Get("path"))
	if !ok {
		send("fail", map[string]interface{}{"from": 0, "to": 0, "message": "文件不存在"})
		send("done", map[string]interface{}{"cached": false, "saved": false})
		return
	}

	st := s.store.Get()
	if st.APIKey == "" || st.BaseURL == "" || st.Model == "" {
		send("fail", map[string]interface{}{"from": 0, "to": 0, "message": "还没有配置 API 密钥，请先点右上角「API 密钥设置」"})
		send("done", map[string]interface{}{"cached": false, "saved": false})
		return
	}

	content := strings.Join(fe.Lines, "\n")
	key := s.cache.Key(st.Model, st.BaseURL, fe.Lang, st.Tone, content)

	// 缓存命中：0 毫秒返回，不产生任何 API 调用。
	if !force {
		if subs, hit := s.cache.Load(key, len(fe.Lines)); hit {
			send("meta", map[string]interface{}{"batches": 1, "from_cache": true, "lines": len(fe.Lines)})
			send("batch", map[string]interface{}{"from": 1, "to": len(fe.Lines), "lines": subs})
			send("done", map[string]interface{}{"cached": true, "saved": false})
			return
		}
	}

	batches := translate.Split(fe.Lines, translate.Threshold, translate.BatchSize)
	send("meta", map[string]interface{}{"batches": len(batches), "from_cache": false, "lines": len(fe.Lines)})

	full := make([]llm.SubLine, len(fe.Lines))
	for i := range full {
		full[i] = llm.SubLine{Line: i + 1, Risk: llm.RiskNone}
	}

	allOK := true   // 每一批都没报错
	allFull := true // 每一批的行号都完整对上了，才敢写缓存
	missingLines := 0
	client := llm.New(st.BaseURL, st.APIKey, st.Model)

	translate.Run(r.Context(), client, fe.Lang, st.Tone, fe.Lines, translate.Workers, func(res translate.Result) {
		if res.Err != nil {
			allOK = false
			send("fail", map[string]interface{}{
				"from": res.Batch.From, "to": res.Batch.To, "message": res.Err.Error(),
			})
			return
		}
		if !res.Full {
			// 部分行号没对上：界面照常显示已回来的部分，但这份结果不写缓存，
			// 并且要明确告诉用户“这批没对齐完”，否则空白/错位会被误认为正常。
			allFull = false
			missingLines += res.Missing
			send("partial", map[string]interface{}{
				"from": res.Batch.From, "to": res.Batch.To, "missing": res.Missing,
			})
		}
		translate.Apply(full, res.Subs)
		send("batch", map[string]interface{}{
			"from": res.Batch.From, "to": res.Batch.To, "lines": res.Subs,
			// partial 为真表示这批没对齐完，前端要标出来，别当成正常字幕铺。
			"partial": !res.Full,
		})
	})

	// 全空结果不落盘：Load 本来就把它当未命中，存了只会每次重译一遍。
	save, empty := shouldSave(allOK, allFull, r.Context().Err(), full)
	if empty {
		send("done", map[string]interface{}{
			"cached": false, "saved": false, "missing": 0, "all_empty": true,
		})
		return
	}
	if save {
		if err := s.cache.Save(key, st.Model, fe.Path, full); err == nil {
			send("done", map[string]interface{}{"cached": false, "saved": true, "missing": 0})
			return
		} else {
			send("done", map[string]interface{}{
				"cached": false, "saved": false, "missing": 0, "cache_error": err.Error(),
			})
			return
		}
	}
	send("done", map[string]interface{}{"cached": false, "saved": false, "missing": missingLines})
}

// shouldSave 判断这份结果是否值得写缓存：每批都成功且完整、请求没被取消，且不是全空。
// allEmpty 单独返回，是为了让前端能把「文件本来就没字幕」和「翻译坏了」区分开。
func shouldSave(allOK, allFull bool, ctxErr error, full []llm.SubLine) (save, allEmpty bool) {
	if !allOK || !allFull || ctxErr != nil {
		return false, false
	}
	if cache.AllEmpty(full) {
		return false, true
	}
	return true, false
}

/* ---------------- 杂项 ---------------- */

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	if n := len(lines); n > 1 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	return lines
}

func sortPaths(paths []string) {
	// 简单的稳定排序：短的（层级浅）优先，其次按字典序。
	for i := 1; i < len(paths); i++ {
		for j := i; j > 0; j-- {
			a, b := paths[j-1], paths[j]
			if lessPath(a, b) {
				break
			}
			paths[j-1], paths[j] = paths[j], paths[j-1]
		}
	}
}

func lessPath(a, b string) bool {
	da := strings.Count(a, "/")
	db := strings.Count(b, "/")
	if da != db {
		return da < db
	}
	return a < b
}
