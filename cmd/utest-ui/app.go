//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"unitest/internal/adbx"
	"unitest/internal/rules"
)

// App 保存运行时状态：配置、规则、用例结果、日志、模板。
type App struct {
	store    *configStore
	dataDir  string
	rulesDir string
	tplDir   string

	mu      sync.Mutex
	files   []rules.File
	cases   []rules.Case
	results map[string]*caseResult
	logs    []logLine
	tpls    []Template

	running bool
	paused  bool
	stopCh  chan struct{}
	started time.Time
	done    int
	total   int
	runSeq  int
	lastMsg string

	// lastOutcome 记录最近一次执行结局："" 未执行 / done 跑完 / stopped 被停止。
	lastOutcome string

	// lastConn 缓存最近一次「测试连接」的结果，用于右栏诊断与标题展示。
	lastConn *connResult

	// adb 设备通道，懒加载；未安装 adb 时各接口返回可读错误。
	adbMu sync.Mutex
	adb   *adbx.Runner
}

type caseResult struct {
	Status string `json:"status"`
	Ms     int64  `json:"ms"`
	Msg    string `json:"msg"`
}

type logLine struct {
	T   string `json:"t"`
	Tag string `json:"tag"`
	M   string `json:"m"`
}

const maxLogLines = 400

func newApp() (*App, error) {
	store, err := newConfigStore()
	if err != nil {
		return nil, fmt.Errorf("配置目录不可用：%w", err)
	}

	app := &App{
		store:   store,
		results: map[string]*caseResult{},
		logs:    []logLine{},
	}

	// WebView2 用户数据放在 LocalAppData，避免与其它程序争用同一实例。
	if base, err := os.UserCacheDir(); err == nil {
		app.dataDir = filepath.Join(base, "UniTest", "WebView2")
		_ = os.MkdirAll(app.dataDir, 0o755)
	}

	app.rulesDir = resolveRulesDir()
	app.tplDir = resolveTemplateDir(app.rulesDir)

	app.appendLog("SYS", fmt.Sprintf("UniTest 引擎初始化完成（%s）", version))
	if err := app.loadRules(); err != nil {
		app.appendLog("SYS", "规则加载失败："+err.Error())
	} else {
		app.appendLog("SYS", fmt.Sprintf("已从 rules/ 载入 %d 条用例：%s", len(app.cases), app.rulesDir))
	}
	app.loadTemplates()
	app.appendLog("SYS", fmt.Sprintf("模板目录：%s（%d 套）", app.tplDir, len(app.tpls)))
	return app, nil
}

func (a *App) appendLog(tag, msg string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.logs = append(a.logs, logLine{T: time.Now().Format("15:04:05"), Tag: tag, M: msg})
	if len(a.logs) > maxLogLines {
		a.logs = a.logs[len(a.logs)-maxLogLines:]
	}
}

// resolveRulesDir 依次查找 exe 同目录 / 上一级 / 工作目录下的 rules。
func resolveRulesDir() string {
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates, filepath.Join(dir, "rules"), filepath.Join(dir, "..", "rules"))
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "rules"))
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return filepath.Clean(p)
		}
	}
	return ""
}

// resolveTemplateDir 模板与 rules 并列；找不到时退回 exe 同目录。
func resolveTemplateDir(rulesDir string) string {
	var candidates []string
	if rulesDir != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(rulesDir), "templates"))
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates, filepath.Join(dir, "templates"), filepath.Join(dir, "..", "templates"))
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return filepath.Clean(p)
		}
	}
	if len(candidates) > 0 {
		_ = os.MkdirAll(candidates[0], 0o755)
		return filepath.Clean(candidates[0])
	}
	return ""
}

func (a *App) loadRules() error {
	if a.rulesDir == "" {
		return fmt.Errorf("未找到 rules 目录（应位于 exe 同目录或其上一级）")
	}
	files, err := rules.LoadDir(a.rulesDir)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.files = files
	a.cases = rules.All(files)
	for _, c := range a.cases {
		if _, ok := a.results[c.ID]; !ok {
			a.results[c.ID] = &caseResult{Status: "idle"}
		}
	}
	return nil
}

// DomainCount 返回各测试域用例数，按规则文件顺序。
func (a *App) domainCount() map[string]int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return rules.CountByDomain(a.files)
}

// domainList 返回 [全部, 各域...] 的稳定顺序键与标题。
func (a *App) domainList() []domainInfo {
	a.mu.Lock()
	files := append([]rules.File(nil), a.files...)
	total := len(a.cases)
	a.mu.Unlock()

	out := []domainInfo{{Key: "all", Title: "全部", Count: total}}
	seen := map[string]bool{}
	for _, f := range files {
		if seen[f.Domain] {
			continue
		}
		seen[f.Domain] = true
		title := f.Title
		if title == "" {
			title = f.Domain
		}
		n := 0
		for _, c := range files {
			if c.Domain == f.Domain {
				n += len(c.Cases)
			}
		}
		out = append(out, domainInfo{Key: f.Domain, Title: title, Count: n})
	}
	return out
}

type domainInfo struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Count int    `json:"count"`
}

// visibleCases 按模式 / 域 / 过滤词筛选执行目标。
// mode: all | p0 | selected；domain 为 all 时表示全部域。
func (a *App) visibleCases(mode, domain, filter string) []rules.Case {
	a.mu.Lock()
	cases := append([]rules.Case(nil), a.cases...)
	a.mu.Unlock()

	out := make([]rules.Case, 0, len(cases))
	lf := lower(filter)
	for _, c := range cases {
		if mode == "p0" && c.Level != "P0" {
			continue
		}
		if domain != "" && domain != "all" && c.Domain != domain {
			continue
		}
		if mode == "selected" && (domain == "" || domain == "all") {
			continue
		}
		if lf != "" && !contains(lower(c.ID), lf) && !contains(lower(c.Name), lf) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func lower(s string) string {
	b := []byte(s)
	for i := 0; i < len(b); i++ {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 32
		}
	}
	return string(b)
}

func contains(s, sub string) bool {
	if sub == "" {
		return true
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
