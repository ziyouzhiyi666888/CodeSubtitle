package main

import (
	"flag"
	"fmt"

	"codesubtitle/internal/app"
)

func main() {
	port := flag.Int("port", 0, "监听端口，0 表示由系统分配空闲端口")
	noBrowser := flag.Bool("no-browser", false, "启动后不自动打开浏览器（调试用）")
	flag.Parse()

	srv, err := app.New()
	if err != nil {
		app.Fatal("CodeSubtitle 启动失败", err.Error())
		return
	}

	url, err := srv.Start(*port)
	if err != nil {
		app.Fatal("CodeSubtitle 启动失败", err.Error())
		return
	}

	app.Logf("服务已启动 %s", url)
	app.Logf("缓存目录 %s", srv.CacheDir())
	fmt.Println("CodeSubtitle 已启动：", url)
	fmt.Println("缓存目录：", srv.CacheDir())

	if !*noBrowser {
		if err := app.OpenBrowser(url); err != nil {
			app.Logf("自动打开浏览器失败：%v", err)
			fmt.Println("自动打开浏览器失败，请手动访问：", url)
		}
	}

	srv.Wait()
}
