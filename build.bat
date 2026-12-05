@echo off
chcp 65001 >nul
setlocal

set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64

echo [1/2] go vet ...
go vet ./...
if errorlevel 1 (
    echo 静态检查未通过，已中止。
    exit /b 1
)

echo [2/2] go build ...
go build -trimpath -ldflags "-s -w -H windowsgui" -o CodeSubtitle.exe .
if errorlevel 1 (
    echo 编译失败。
    exit /b 1
)

echo.
echo 完成：CodeSubtitle.exe
echo 双击即可运行，不会弹出命令行黑框。
endlocal
