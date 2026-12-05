package app

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

func TestGuardRequiresTokenOnAPI(t *testing.T) {
	s := &Server{token: "secret"}
	h := s.guard(okHandler())

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("无令牌访问 /api 应为 403，实际 %d", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	req.AddCookie(&http.Cookie{Name: tokenCookie, Value: "secret"})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("带正确令牌应放行，实际 %d", rec.Code)
	}
}

func TestGuardAllowsIndexWithoutToken(t *testing.T) {
	s := &Server{token: "secret"}
	h := s.guard(okHandler())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("首页必须能直接打开，实际 %d", rec.Code)
	}
}

func TestGuardRejectsCrossSitePost(t *testing.T) {
	s := &Server{token: "secret"}
	h := s.guard(okHandler())

	req := httptest.NewRequest(http.MethodPost, "/api/config", nil)
	req.Header.Set("Origin", "http://evil.example")
	req.AddCookie(&http.Cookie{Name: tokenCookie, Value: "secret"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("跨站 POST 应被拒绝，实际 %d", rec.Code)
	}
}

// 用真实 listener 覆盖「合法同源 POST 放行」这条路径：
// 之前所有用例都在 ln==nil 下跑，hostAllowed 直接返回 true，等于没测。
func TestGuardAllowsSameOriginPost(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	defer ln.Close()

	s := &Server{token: "secret", ln: ln}
	h := s.guard(okHandler())
	addr := ln.Addr().String()

	req := httptest.NewRequest(http.MethodPost, "http://"+addr+"/api/config", nil)
	req.Host = addr
	req.Header.Set("Origin", "http://"+addr)
	req.AddCookie(&http.Cookie{Name: tokenCookie, Value: "secret"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("同源 POST 应放行，实际 %d", rec.Code)
	}

	// 同一个请求，换成恶意 Host：DNS rebinding 必须被拦。
	bad := httptest.NewRequest(http.MethodGet, "http://"+addr+"/api/state", nil)
	bad.Host = "evil.example"
	bad.AddCookie(&http.Cookie{Name: tokenCookie, Value: "secret"})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, bad)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("非法 Host 应被拒绝，实际 %d", rec.Code)
	}
}

func TestValidBaseURL(t *testing.T) {
	good := []string{"https://api.deepseek.com", "http://localhost:11434/v1", "http://127.0.0.1:8080/v1"}
	bad := []string{"", "file:///c:/x", "api.deepseek.com", "ftp://x"}
	for _, s := range good {
		if !validBaseURL(s) {
			t.Errorf("应接受 %q", s)
		}
	}
	for _, s := range bad {
		if validBaseURL(s) {
			t.Errorf("应拒绝 %q", s)
		}
	}
}

// 令牌 Cookie 必须 HttpOnly 且 SameSite=Strict：前端从不读它，脚本也不该能读。
func TestIndexCookieIsHttpOnly(t *testing.T) {
	s := &Server{token: "secret"}
	rec := httptest.NewRecorder()
	s.handleIndex(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	var got *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == tokenCookie {
			got = c
		}
	}
	if got == nil {
		t.Fatal("首页应下发令牌 Cookie")
	}
	if !got.HttpOnly {
		t.Error("令牌 Cookie 必须 HttpOnly")
	}
	if got.SameSite != http.SameSiteStrictMode {
		t.Error("令牌 Cookie 必须 SameSite=Strict")
	}
	if got.Value != "secret" {
		t.Errorf("令牌值不对: %q", got.Value)
	}
}
