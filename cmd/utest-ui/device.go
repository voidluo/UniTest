//go:build windows

package main

// 设备通道：ADB 状态、设备列表、shell 调试、截图。
// 命令会真实作用在设备上，危险指令在服务端直接拦截。
import (
	"context"
	"net/http"
	"strings"
	"time"

	"unitest/internal/adbx"
)

// runner 懒加载 adb，未安装时返回可读错误而不是让程序起不来。
func (a *App) adbRunner() (*adbx.Runner, error) {
	a.adbMu.Lock()
	defer a.adbMu.Unlock()
	if a.adb != nil {
		return a.adb, nil
	}
	r, err := adbx.Locate("")
	if err != nil {
		return nil, err
	}
	a.adb = r
	return r, nil
}

// adbLazy 返回 adb 客户端，未安装时返回 nil（设备用例会按跳过处理）。
func (a *App) adbLazy() *adbx.Runner {
	r, err := a.adbRunner()
	if err != nil {
		return nil
	}
	return r
}

// pickDevice 选择目标设备：优先用请求指定的，否则取第一台在线已授权设备。
func (a *App) pickDevice(prefer string) string {
	if strings.TrimSpace(prefer) != "" {
		return strings.TrimSpace(prefer)
	}
	r, err := a.adbRunner()
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	list, err := r.Devices(ctx)
	if err != nil {
		return ""
	}
	for _, d := range list {
		if d.State == "device" {
			return d.Serial
		}
	}
	return ""
}

// blockedShell 拦截会重启、擦除或破坏系统的命令，避免调试通道被误用。
var blockedShell = []string{
	"reboot", "recovery", "wipe", "erase", "format", "factory", "flash",
	"fastboot", "install-recovery", "rm -rf /", "mkfs", "dd if=",
	"pm uninstall", "pm clear", "am force-stop android",
}

func blockedShellCmd(cmd string) (string, bool) {
	c := strings.ToLower(strings.TrimSpace(cmd))
	for _, b := range blockedShell {
		if strings.HasPrefix(c, b) || strings.Contains(c, " "+b) {
			return b, true
		}
	}
	return "", false
}

func (a *App) handleADBStatus(w http.ResponseWriter, r *http.Request) {
	r2, err := a.adbRunner()
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "available": false, "error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	ver, verr := r2.Version(ctx)
	resp := map[string]any{
		"ok":        true,
		"available": r2.Available(),
		"path":      r2.Path(),
		"version":   ver,
	}
	if verr != nil {
		resp["ok"] = false
		resp["error"] = verr.Error()
	}
	writeJSON(w, 200, resp)
}

func (a *App) handleADBRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "只支持 POST")
		return
	}
	rn, err := a.adbRunner()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	_, _ = rn.Exec(ctx, "kill-server")
	time.Sleep(400 * time.Millisecond)
	if err := rn.StartServer(ctx); err != nil {
		writeErr(w, 500, "启动 adb 服务失败："+err.Error())
		return
	}
	a.appendLog("SYS", "adb 服务已重启")
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) handleDevices(w http.ResponseWriter, r *http.Request) {
	rn, err := a.adbRunner()
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "devices": []any{}, "error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	list, err := rn.Devices(ctx)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "devices": []any{}, "error": err.Error()})
		return
	}
	if list == nil {
		list = []adbx.Device{}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "devices": list, "count": len(list)})
}

func (a *App) handleDeviceShell(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "只支持 POST")
		return
	}
	var req struct {
		Serial string `json:"serial"`
		Cmd    string `json:"cmd"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, 400, "请求格式错误："+err.Error())
		return
	}
	req.Cmd = strings.TrimSpace(req.Cmd)
	if req.Cmd == "" {
		writeErr(w, 400, "命令不能为空")
		return
	}
	if hit, bad := blockedShellCmd(req.Cmd); bad {
		a.appendLog("SYS", "已拦截危险命令："+req.Cmd)
		writeErr(w, 400, "出于安全考虑，已拦截包含「"+hit+"」的命令")
		return
	}

	rn, err := a.adbRunner()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	out, err := rn.Shell(ctx, req.Serial, req.Cmd)
	dur := time.Since(start).Milliseconds()

	a.appendLog("RUN", "adb shell ["+req.Serial+"] "+req.Cmd)
	resp := map[string]any{"ok": err == nil, "output": out, "durationMs": dur, "serial": req.Serial}
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSON(w, 200, resp)
}

func (a *App) handleDeviceShot(w http.ResponseWriter, r *http.Request) {
	serial := r.URL.Query().Get("serial")
	rn, err := a.adbRunner()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	png, err := rn.Screenshot(ctx, serial)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
}
