package app

import (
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
