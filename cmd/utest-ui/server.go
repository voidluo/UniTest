//go:build windows

package main

// 本地 HTTP 服务：给内嵌 WebView2 提供界面与 JSON 接口。
// 只监听 127.0.0.1 的随机端口，不对外暴露。
import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *App) routes() (*http.ServeMux, error) {
	sub, err := staticFS()
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/state", a.handleState)
	mux.HandleFunc("/api/config", a.handleConfig)
	mux.HandleFunc("/api/config/test", a.handleConfigTest)
	mux.HandleFunc("/api/reload", a.handleReload)
	mux.HandleFunc("/api/run", a.handleRun)
	mux.HandleFunc("/api/run/status", a.handleRunStatus)
	mux.HandleFunc("/api/stop", a.handleStop)
	mux.HandleFunc("/api/pause", a.handlePause)
	mux.HandleFunc("/api/reset", a.handleReset)
	mux.HandleFunc("/api/logs", a.handleLogs)
	mux.HandleFunc("/api/templates", a.handleTemplates)
	mux.HandleFunc("/api/templates/delete", a.handleTemplateDelete)
	mux.HandleFunc("/api/export", a.handleExport)
	mux.HandleFunc("/api/reveal", a.handleReveal)
	mux.HandleFunc("/api/adb/status", a.handleADBStatus)
	mux.HandleFunc("/api/adb/restart", a.handleADBRestart)
	mux.HandleFunc("/api/devices", a.handleDevices)
	mux.HandleFunc("/api/device/shell", a.handleDeviceShell)
	mux.HandleFunc("/api/device/screenshot", a.handleDeviceShot)
	mux.HandleFunc("/api/device/precheck", a.handlePrecheck)
	mux.HandleFunc("/api/device/wipe-enterprise", a.handleWipeEnterprise)
	mux.HandleFunc("/api/policy/list", a.handlePolicyList)
	mux.HandleFunc("/api/policy/distribute", a.handlePolicyDistribute)
	mux.HandleFunc("/api/exit", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
		go func() { time.Sleep(150 * time.Millisecond); os.Exit(0) }()
	})

	fileServer := http.FileServer(http.FS(sub))
	mux.Handle("/", fileServer)
	return mux, nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"ok": false, "error": msg})
}

func decodeBody(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	return dec.Decode(v)
}

type caseDTO struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Domain string `json:"domain"`
	Level  string `json:"level"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Ms     int64  `json:"ms"`
	Msg    string `json:"msg"`
}

func (a *App) handleState(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	raw := a.cases
	results := make(map[string]*caseResult, len(a.results))
	for k, v := range a.results {
		cp := *v
		results[k] = &cp
	}
	running := a.running
	paused := a.paused
	done, total := a.done, a.total
	logs := append([]logLine(nil), a.logs...)
	tpls := append([]Template(nil), a.tpls...)
	rulesDir, tplDir := a.rulesDir, a.tplDir
	outcome := a.lastOutcome
	a.mu.Unlock()

	list := make([]caseDTO, 0, len(raw))
	pass, fail, skip := 0, 0, 0
	for _, c := range raw {
		res := results[c.ID]
		st, ms, msg := "idle", int64(0), ""
		if res != nil {
			st, ms, msg = res.Status, res.Ms, res.Msg
		}
		switch st {
		case "pass":
			pass++
		case "fail":
			fail++
		case "skip":
			skip++
		}
		list = append(list, caseDTO{
			ID: c.ID, Name: c.Name, Domain: c.Domain, Level: c.Level, Kind: c.Kind,
			Status: st, Ms: ms, Msg: msg,
		})
	}

	cfg := a.store.snapshot()

	writeJSON(w, 200, map[string]any{
		"ok":        true,
		"version":   version,
		"platform":  a.platformName(),
		"config":    cfg,
		"rulesDir":  rulesDir,
		"tplDir":    tplDir,
		"domains":   a.domainList(),
		"cases":     list,
		"templates": tpls,
		"running":   running,
		"paused":    paused,
		"outcome":   outcome,
		"progress":  map[string]int{"done": done, "total": total},
		"stats":     map[string]int{"total": len(list), "pass": pass, "fail": fail, "skip": skip},
		"logs":      logs,
		"lastConn":  a.lastConnSnapshot(),
	})
}

func (a *App) platformName() string {
	if c := a.lastConnSnapshot(); c != nil && c.Platform != "" {
		return c.Platform
	}
	return "移动设备管控平台"
}

type configReq struct {
	BaseURL  string `json:"baseURL"`
	Tenant   string `json:"tenant"`
	Username string `json:"username"`
	Password string `json:"password"`
	Clear    bool   `json:"clear"`
}

func (a *App) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, 200, map[string]any{"ok": true, "config": a.store.snapshot()})
	case http.MethodPost:
		var req configReq
		if err := decodeBody(r, &req); err != nil {
			writeErr(w, 400, "请求格式错误："+err.Error())
			return
		}
		if err := a.store.update(req.BaseURL, req.Tenant, req.Username, req.Password, req.Clear); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		a.appendLog("SYS", "连接信息已保存："+req.BaseURL)
		writeJSON(w, 200, map[string]any{"ok": true, "config": a.store.snapshot()})
	default:
		writeErr(w, 405, "只支持 GET / POST")
	}
}

func (a *App) handleConfigTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "只支持 POST")
		return
	}
	var req configReq
	if err := decodeBody(r, &req); err != nil && err.Error() != "EOF" {
		writeErr(w, 400, "请求格式错误："+err.Error())
		return
	}
	base, tenant, user, pwd, has := a.store.view()
	if strings.TrimSpace(req.BaseURL) != "" {
		if n, err := normalizeBaseURL(req.BaseURL); err == nil {
			base = n
		}
	}
	if strings.TrimSpace(req.Tenant) != "" {
		tenant = req.Tenant
	}
	if strings.TrimSpace(req.Username) != "" {
		user = req.Username
	}
	if req.Password != "" {
		pwd = req.Password
	}
	if base == "" || user == "" || (!has && pwd == "") {
		writeErr(w, 400, "请先填写完整的地址、租户、用户名与密码")
		return
	}

	res := testConnection(base, tenant, user, pwd)
	a.setLastConn(&res)
	if res.OK {
		a.appendLog("SYS", fmt.Sprintf("连接成功：%s · %s · %dms", res.Platform, res.License, res.LatencyMs))
	} else {
		a.appendLog("SYS", "连接失败："+res.Message)
	}
	writeJSON(w, 200, res)
}

func (a *App) handleReload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "只支持 POST")
		return
	}
	if err := a.loadRules(); err != nil {
		a.appendLog("SYS", "规则加载失败："+err.Error())
		writeErr(w, 400, err.Error())
		return
	}
	a.loadTemplates()
	a.appendLog("SYS", fmt.Sprintf("重新加载完成：%d 条用例，%d 套模板", len(a.cases), len(a.tpls)))
	writeJSON(w, 200, map[string]any{
		"ok": true, "cases": len(a.cases), "templates": len(a.tpls), "rulesDir": a.rulesDir,
	})
}

type runReq struct {
	Mode    string          `json:"mode"`
	Domain  string          `json:"domain"`
	Filter  string          `json:"filter"`
	Par     int             `json:"par"`
	Timeout int             `json:"timeout"`
	Sw      map[string]bool `json:"sw"`
	TplName string          `json:"tplName"`
	// Device 目标设备序列号；为空时自动取第一台在线设备。
	Device string `json:"device"`
}

func (a *App) handleRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "只支持 POST")
		return
	}
	var req runReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, 400, "请求格式错误："+err.Error())
		return
	}
	base, tenant, user, pwd, has := a.store.view()
	if user == "" || !has {
		writeErr(w, 400, "请先在「连接配置」中填写并保存用户名与密码")
		return
	}

	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		writeErr(w, 409, "已有任务在执行中")
		return
	}
	a.mu.Unlock()

	targets := a.visibleCases(req.Mode, req.Domain, req.Filter)
	if len(targets) == 0 {
		writeErr(w, 400, "当前筛选条件下没有可执行的用例")
		return
	}
	if req.Par <= 0 {
		req.Par = 1
	}
	if req.Timeout <= 0 {
		req.Timeout = 15000
	}

	a.mu.Lock()
	a.running = true
	a.paused = false
	a.lastOutcome = ""
	stop := make(chan struct{})
	a.stopCh = stop
	a.total = len(targets)
	a.done = 0
	a.runSeq++
	seq := a.runSeq
	for _, c := range targets {
		a.results[c.ID] = &caseResult{Status: "idle"}
	}
	a.mu.Unlock()

	tpl := req.TplName
	if tpl == "" {
		tpl = "临时配置"
	}
	a.appendLog("SYS", fmt.Sprintf("开始执行 · 模板「%s」· 模式 %s · %d 条用例", tpl, modeLabel(req.Mode), len(targets)))

	go a.execCases(seq, targets, mdmConfigOf(base, tenant, user, pwd), req, stop)

	writeJSON(w, 200, map[string]any{"ok": true, "runId": seq, "total": len(targets)})
}

func modeLabel(m string) string {
	switch m {
	case "p0":
		return "P0 冒烟"
	case "selected":
		return "仅选中域"
	}
	return "全量回归"
}

func (a *App) handleRunStatus(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	running := a.running
	done, total, seq := a.done, a.total, a.runSeq
	stop := a.stopCh
	a.mu.Unlock()
	_ = stop

	writeJSON(w, 200, map[string]any{
		"ok": true, "running": running, "done": done, "total": total, "runId": seq,
	})
}

func (a *App) handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "只支持 POST")
		return
	}
	a.mu.Lock()
	if !a.running || a.stopCh == nil {
		a.mu.Unlock()
		writeErr(w, 400, "当前没有正在执行的任务")
		return
	}
	close(a.stopCh)
	a.stopCh = nil
	a.paused = false
	a.mu.Unlock()
	a.appendLog("SYS", "已请求停止，等待当前用例结束")
	writeJSON(w, 200, map[string]any{"ok": true})
}

// handlePause 暂停 / 继续；暂停在用例之间生效。
func (a *App) handlePause(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "只支持 POST")
		return
	}
	var req struct {
		Paused bool `json:"paused"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, 400, "请求格式错误："+err.Error())
		return
	}
	a.mu.Lock()
	if !a.running {
		a.mu.Unlock()
		writeErr(w, 400, "当前没有正在执行的任务")
		return
	}
	a.paused = req.Paused
	a.mu.Unlock()
	if req.Paused {
		a.appendLog("SYS", "已暂停：当前用例执行完后不再开始新用例")
	} else {
		a.appendLog("SYS", "继续执行")
	}
	writeJSON(w, 200, map[string]any{"ok": true, "paused": req.Paused})
}

// handleReset 清空全部结果，回到待运行。
func (a *App) handleReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "只支持 POST")
		return
	}
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		writeErr(w, 400, "请先停止当前任务再重置")
		return
	}
	for k := range a.results {
		a.results[k] = &caseResult{Status: "idle"}
	}
	a.done, a.total = 0, 0
	a.lastOutcome = ""
	a.mu.Unlock()
	a.appendLog("SYS", "已重置全部结果")
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) handleLogs(w http.ResponseWriter, r *http.Request) {
	since := 0
	if v := r.URL.Query().Get("since"); v != "" {
		_, _ = fmt.Sscanf(v, "%d", &since)
	}
	a.mu.Lock()
	logs := append([]logLine(nil), a.logs...)
	total := len(a.logs)
	a.mu.Unlock()
	if since < 0 || since > total {
		since = 0
	}
	writeJSON(w, 200, map[string]any{"ok": true, "logs": logs[since:], "cursor": total})
}

func (a *App) handleTemplates(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, 200, map[string]any{"ok": true, "templates": a.templateList(), "dir": a.tplDir})
	case http.MethodPost:
		var t Template
		if err := decodeBody(r, &t); err != nil {
			writeErr(w, 400, "请求格式错误："+err.Error())
			return
		}
		saved, err := a.saveTemplate(t)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "template": saved, "templates": a.templateList()})
	default:
		writeErr(w, 405, "只支持 GET / POST")
	}
}

func (a *App) handleTemplateDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "只支持 POST")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, 400, "请求格式错误："+err.Error())
		return
	}
	if err := a.deleteTemplate(req.Name); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "templates": a.templateList()})
}

func (a *App) handleExport(w http.ResponseWriter, r *http.Request) {
	domain := r.URL.Query().Get("domain")
	path, count, err := a.exportXLSX(domain)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	a.appendLog("SYS", fmt.Sprintf("已导出 %d 条结果 → %s", count, path))
	writeJSON(w, 200, map[string]any{"ok": true, "path": path, "count": count})
}

func (a *App) handleReveal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, 400, "请求格式错误："+err.Error())
		return
	}
	if req.Path == "" {
		req.Path = a.rulesDir
	}
	dir := req.Path
	if st, err := os.Stat(dir); err == nil && !st.IsDir() {
		dir = filepath.Dir(dir)
	}
	if err := revealInExplorer(dir); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
