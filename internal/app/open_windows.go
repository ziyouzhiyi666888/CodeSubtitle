//go:build windows

package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	procMessageBox = user32.NewProc("MessageBoxW")
)

// OpenBrowser 用系统默认浏览器打开控制台。
// 走 rundll32 而不是 cmd /c start，是为了不闪出任何控制台窗口。
func OpenBrowser(url string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// Fatal 在 GUI 模式下没有黑框可打印，只能弹窗 + 落一份日志。
func Fatal(title, msg string) {
	logPath := filepath.Join(os.TempDir(), "CodeSubtitle-error.log")
	_ = os.WriteFile(logPath, []byte(time.Now().Format(time.RFC3339)+"\n"+msg+"\n"), 0o600)

	text := msg + "\n\n（详细信息已写入 " + logPath + "）"
	textPtr, _ := syscall.UTF16PtrFromString(text)
	titlePtr, _ := syscall.UTF16PtrFromString(title)

	procMessageBox.Call(
		0,
		uintptr(unsafe.Pointer(textPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		0x10, // MB_ICONERROR
	)

	// 和非 Windows 分支保持一致：启动失败必须是失败退出码，
	// 否则批处理/快捷方式会把“弹了个错误框然后退出”当成启动成功。
	os.Exit(1)
}

// Logf 在 GUI 模式下写到调试日志，便于排查启动问题。
func Logf(format string, args ...interface{}) {
	line := fmt.Sprintf(format, args...)
	f, err := os.OpenFile(filepath.Join(os.TempDir(), "CodeSubtitle.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(time.Now().Format("2006-01-02 15:04:05 ") + line + "\n")
}
