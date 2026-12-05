//go:build !windows

package app

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// OpenBrowser 在 macOS / Linux 上打开默认浏览器，便于开发期自测。
func OpenBrowser(url string) error {
	cmd := "xdg-open"
	if runtime.GOOS == "darwin" {
		cmd = "open"
	}
	return exec.Command(cmd, url).Start()
}

// Fatal 非 Windows 平台直接打到控制台。
func Fatal(title, msg string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, msg)
	os.Exit(1)
}

// Logf 非 Windows 平台打到标准输出。
func Logf(format string, args ...interface{}) {
	fmt.Printf(time.Now().Format("15:04:05 ")+format+"\n", args...)
}
