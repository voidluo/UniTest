//go:build windows

// UniTest 桌面版：原生 WebView2 窗口（独立程序，非浏览器）+ 本地 HTTP 服务 + 外部规则/模板文件。
//
// 界面为内嵌 HTML，窗口由 WebView2 承载；用例从 rules/*.json 读取，模板存 templates/*.json，
// 改规则或模板都不需要重新编译 exe。
package main

import (
	"embed"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jchv/go-webview2"
)

//go:embed web
var webFS embed.FS

const version = "0.4.0-webview"

func main() {
	logf("=== 启动 %s", version)

	app, err := newApp()
	if err != nil {
		logf("初始化失败: %v", err)
		nativeMsgBox("UniTest 启动失败", err.Error())
		return
	}

	addr, err := app.serve()
	if err != nil {
		logf("本地服务启动失败: %v", err)
		nativeMsgBox("UniTest 启动失败", "本地服务启动失败："+err.Error())
		return
	}
	logf("本地服务: %s", addr)

	// 按屏幕工作区决定初始窗口，避免在小屏/高缩放下窗口超出屏幕被裁。
	aw, ah := workArea()
	winW, winH := 1360, 1020
	if aw > 0 && ah > 0 {
		if winW > aw-60 {
			winW = aw - 60
		}
		if winH > ah-60 {
			winH = ah - 60
		}
	}
	if winW < 900 {
		winW = 900
	}
	if winH < 640 {
		winH = 640
	}
	logf("窗口尺寸: %dx%d（工作区 %dx%d）", winW, winH, aw, ah)

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  app.dataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  "UniTest — MDM 自动化测试工具",
			Width:  uint(winW),
			Height: uint(winH),
			Center: true,
		},
	})
	if w == nil {
		logf("WebView2 不可用")
		nativeMsgBox("无法创建窗口",
			"未检测到 WebView2 运行时。\n\n请安装 Microsoft Edge WebView2 Runtime 后重试：\nhttps://go.microsoft.com/fwlink/p/?LinkId=2124703")
		return
	}
	defer w.Destroy()

	// 限制最小窗口尺寸，避免拖得过小把三栏挤变形；小屏上自动收敛到工作区内。
	minW, minH := 1100, 800
	if aw > 0 && minW > aw-60 {
		minW = aw - 60
	}
	if ah > 0 && minH > ah-60 {
		minH = ah - 60
	}
	if hwnd := w.Window(); hwnd != nil {
		installMinTrackSize(uintptr(hwnd), int32(minW), int32(minH))
		logf("最小窗口尺寸: %dx%d", minW, minH)
	}

	w.Navigate("http://" + addr + "/")
	logf("窗口已创建，加载 http://%s/", addr)
	w.Run()
	logf("=== 窗口退出")
}

// logf 追加写入 exe 同目录的 startup.log，便于现场排障。
func logf(format string, args ...any) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	p := filepath.Join(filepath.Dir(exe), "startup.log")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

// serve 在 127.0.0.1 上启动服务，默认随机端口（UNITEST_PORT 可固定，便于自动化验证）。
func (a *App) serve() (string, error) {
	addr := "127.0.0.1:0"
	if p := strings.TrimSpace(os.Getenv("UNITEST_PORT")); p != "" {
		addr = "127.0.0.1:" + p
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", err
	}
	mux, err := a.routes()
	if err != nil {
		return "", err
	}
	go func() {
		srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		if err := srv.Serve(ln); err != nil {
			logf("服务退出: %v", err)
		}
	}()
	return ln.Addr().String(), nil
}

// staticFS 返回内嵌的 web 目录。
func staticFS() (fs.FS, error) {
	return fs.Sub(webFS, "web")
}
