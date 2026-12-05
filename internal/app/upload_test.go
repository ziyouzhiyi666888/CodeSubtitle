package app

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 真正打调用点：如果有人把 routes.go 里的 addTrimmed 换回 add，
// 这条测试必须挂——上一轮的 TestAddTrimmedCapsAtCallSite 只锁了函数体。
func TestUploadCapsSessionsAtCallSite(t *testing.T) {
	s := &Server{sessions: newSessionManager()}

	for i := 0; i < MaxSessions+1; i++ {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, err := mw.CreateFormFile("file", "a.go")
		if err != nil {
			t.Fatalf("构造上传体失败: %v", err)
		}
		if _, err := fw.Write([]byte("package a\n")); err != nil {
			t.Fatalf("写入上传体失败: %v", err)
		}
		if err := mw.Close(); err != nil {
			t.Fatalf("关闭上传体失败: %v", err)
		}

		req := httptest.NewRequest(http.MethodPost, "/api/upload", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		s.handleUpload(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("第 %d 次上传失败: %d %s", i+1, rec.Code, rec.Body.String())
		}
	}

	if n := len(s.sessions.all()); n != MaxSessions {
		t.Fatalf("第 %d 次导入后应只剩 %d 个会话，实际 %d", MaxSessions+1, MaxSessions, n)
	}
}
