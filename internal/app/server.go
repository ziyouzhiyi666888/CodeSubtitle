package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"codesubtitle/internal/cache"
	"codesubtitle/internal/config"
	"codesubtitle/internal/web"
)

// Version 会显示在界面上，方便用户确认拿到的是哪一版。
const Version = "1.0.0"

// Server 是整个本地控制台：HTTP 服务 + 配置 + 缓存 + 会话。
type Server struct {
	store    *config.Store
	cache    *cache.Cache
	sessions *sessionManager
	httpSrv  *http.Server
	ln       net.Listener
	url      string

	stopOnce sync.Once
	stopCh   chan struct{}
}

// New 装配所有依赖。任何一步失败都直接返回，不做“降级运行”——
// 配置和缓存都写不进去的机器上，这个工具没有意义。
func New() (*Server, error) {
	store, err := config.NewStore()
	if err != nil {
		return nil, fmt.Errorf("找不到可写目录（配置需要落盘）：%v", err)
	}

	exeDir := "."
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}

	c := cache.New(exeDir, store.Dir())
	c.Prune(30 * 24 * time.Hour)

	s := &Server{
		store:    store,
		cache:    c,
		sessions: newSessionManager(),
		stopCh:   make(chan struct{}),
	}

	mux := http.NewServeMux()
	s.routes(mux)
	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s, nil
}

// Start 在 127.0.0.1 上监听。port 传 0 表示由系统分配空闲端口。
func (s *Server) Start(port int) (string, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", fmt.Errorf("端口 %d 被占用或无法监听：%v", port, err)
	}
	s.ln = ln
	s.url = "http://" + ln.Addr().String()

	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	go s.sweep()
	return s.url, nil
}

// URL 返回控制台地址。
func (s *Server) URL() string { return s.url }

// CacheDir 返回实际生效的缓存目录。
func (s *Server) CacheDir() string { return s.cache.Dir() }

// Wait 阻塞直到收到退出信号。GUI 程序没有控制台，主要靠 /api/shutdown 退出。
func (s *Server) Wait() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	select {
	case <-ch:
	case <-s.stopCh:
	}
	s.Shutdown()
}

// Shutdown 停服务并清理临时副本。用户的原始文件从头到尾没被碰过。
func (s *Server) Shutdown() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.httpSrv.Shutdown(ctx)

		for _, sess := range s.sessions.all() {
			if sess.Dir != "" {
				_ = os.RemoveAll(sess.Dir)
			}
		}
	})
}

func (s *Server) sweep() {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			for _, dir := range s.sessions.reclaim(6 * time.Hour) {
				if dir != "" {
					_ = os.RemoveAll(dir)
				}
			}
			s.cache.Prune(30 * 24 * time.Hour)
		case <-s.stopCh:
			return
		}
	}
}

func (s *Server) routes(mux *http.ServeMux) {
	sub, err := fs.Sub(web.Files, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(sub))))
	mux.HandleFunc("/", s.handleIndex)

	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/test", s.handleTest)
	mux.HandleFunc("/api/models", s.handleModels)
	mux.HandleFunc("/api/upload", s.handleUpload)
	mux.HandleFunc("/api/file", s.handleFile)
	mux.HandleFunc("/api/translate", s.handleTranslate)
	mux.HandleFunc("/api/shutdown", s.handleShutdown)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := web.Files.ReadFile("static/index.html")
	if err != nil {
		http.Error(w, "界面资源缺失", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodPost) {
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true})
	go func() {
		time.Sleep(120 * time.Millisecond)
		s.Shutdown()
		os.Exit(0)
	}()
}

func randomID(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}
