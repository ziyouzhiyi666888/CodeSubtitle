package web

import "embed"

// Files 把前端资源打进二进制，保证 exe 单文件可运行、断网可用。
//
//go:embed static
var Files embed.FS
