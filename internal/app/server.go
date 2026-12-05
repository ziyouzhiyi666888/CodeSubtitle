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
	"strings"
	"sync"
	"syscall"
	"time"

	"codesubtitle/internal/cache"
	"codesubtitle/internal/config"
	"codesubtitle/internal/web"
)

// Version 会显示在界面上，方便用户确认拿到的是哪一版。
const Version = "1.0.1"

// Server 是整个本地控制台：HTTP 服务 + 配置 + 缓存 + 会话。
type Server struct {
	store    *config.Store
	cache    *cache.Cache
	sessions *sessionManager
	httpSrv  *http.Server
	ln       net.Listener
	url      string
	// token 是每个进程随机生成的访问令牌，通过首页 Cookie 下发给浏览器。
	// 用来挡住恶意网页对 127.0.0.1 的跨站请求（CSRF / DNS rebinding）。
	token string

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
		token:    randomID(16),
	}

	mux := http.NewServeMux()
	s.routes(mux)
	s.httpSrv = &http.Server{
		Handler:           s.guard(mux),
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

func (s *Server) routes(mux *http.ServeMux) {	sub, err := fs.Sub(web.Files, "static")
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

// tokenCookie 是访问令牌的 Cookie 名。用 Cookie 而不是自定义头，
// 是因为 EventSource 不能自己加头，而浏览器会自动带上同源 Cookie。
const tokenCookie = "cs_token"

// guard 是本机服务的安全闸门，挡三类攻击：
//  1. DNS rebinding：Host 必须是本机地址，攻击域名解析到 127.0.0.1 也会被 Host 校验拦住；
//  2. CSRF：非 GET 请求的 Origin 必须是本机自身；
//  3. 未授权调用：/api/* 必须带首页下发的随机令牌。
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hostAllowed(r.Host) {
			writeErr(w, http.StatusForbidden, "只允许从本机访问该服务")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" && !s.originAllowed(o) {
				writeErr(w, http.StatusForbidden, "跨站请求已被拒绝")
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && !s.tokenOK(r) {
			writeErr(w, http.StatusForbidden, "缺少访问令牌，请从桌面重新打开 CodeSubtitle")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// hostAllowed：监听在 127.0.0.1:port，只接受这个地址或 localhost 同名端口。
func (s *Server) hostAllowed(host string) bool {
	if s.ln == nil {
		return true
	}
	addr := s.ln.Addr().String()
	if host == addr {
		return true
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	return host == "localhost:"+port || host == "127.0.0.1:"+port || host == "[::1]:"+port
}

func (s *Server) selfURLs() []string {
	if s.ln == nil {
		return nil
	}
	addr := s.ln.Addr().String()
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return []string{"http://" + addr}
	}
	return []string{
		"http://" + addr,
		"http://localhost:" + port,
		"http://[::1]:" + port,
	}
}

func (s *Server) originAllowed(origin string) bool {
	for _, u := range s.selfURLs() {
		if strings.EqualFold(origin, u) {
			return true
		}
	}
	return false
}

func (s *Server) tokenOK(r *http.Request) bool {
	if c, err := r.Cookie(tokenCookie); err == nil && c.Value == s.token {
		return true
	}
	if r.URL.Query().Get("t") == s.token {
		return true
	}
	return r.Header.Get("X-CS-Token") == s.token
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	// 首次打开就把令牌写进 Cookie，之后同源请求自动携带。
	http.SetCookie(w, &http.Cookie{
		Name:     tokenCookie,
		Value:    s.token,
		Path:     "/",
		HttpOnly: false,
		SameSite: http.SameSiteStrictMode,
	})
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
