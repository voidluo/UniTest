//go:build windows

package main

// 模板：把「执行模式 + 测试域 + 过滤词 + 并发/超时 + 六项策略」存成可复用的 JSON。
// 内置模板写死在代码里，用户模板存 templates/<名称>.json，改模板不需要重新编译 exe。
import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Template struct {
	Name      string          `json:"name"`
	Builtin   bool            `json:"builtin"`
	Mode      string          `json:"mode"`
	Domain    string          `json:"domain"`
	Filter    string          `json:"filter"`
	Par       int             `json:"par"`
	Timeout   int             `json:"timeout"`
	Sw        map[string]bool `json:"sw"`
	Desc      string          `json:"desc,omitempty"`
	UpdatedAt string          `json:"updatedAt,omitempty"`
}

// swKeys 与前端开关一一对应。
var swKeys = []string{"trace", "retry", "safe", "autoExport", "log", "onlyFail"}

func builtinTemplates() []Template {
	return []Template{
		{
			Name: "全量回归", Builtin: true, Mode: "all", Domain: "all", Par: 4, Timeout: 15000,
			Sw:   map[string]bool{"trace": true, "retry": false, "safe": true, "autoExport": false, "log": true, "onlyFail": false},
			Desc: "执行当前范围内全部用例，保留失败留痕与接口日志，屏蔽破坏性操作。",
		},
		{
			Name: "P0 冒烟", Builtin: true, Mode: "p0", Domain: "all", Par: 1, Timeout: 10000,
			Sw:   map[string]bool{"trace": true, "retry": true, "safe": true, "autoExport": false, "log": false, "onlyFail": false},
			Desc: "只跑 P0 核心链路，串行执行并开启一次失败重试，适合每次改动后快速过一遍。",
		},
		{
			Name: "只读巡检", Builtin: true, Mode: "all", Domain: "conf", Par: 2, Timeout: 12000,
			Sw:   map[string]bool{"trace": false, "retry": false, "safe": true, "autoExport": true, "log": false, "onlyFail": false},
			Desc: "聚焦系统设置与授权余量，跑完自动导出 Excel 报告。",
		},
		{
			Name: "设备域专项", Builtin: true, Mode: "selected", Domain: "device", Par: 4, Timeout: 15000,
			Sw:   map[string]bool{"trace": true, "retry": true, "safe": true, "autoExport": false, "log": true, "onlyFail": false},
			Desc: "只跑设备域的用例，过滤编号 DEV-，开启失败重试与接口日志。",
		},
	}
}

// loadTemplates 合并内置与本地模板文件，内置在前、同名时内置优先。
func (a *App) loadTemplates() {
	list := builtinTemplates()
	builtinNames := map[string]bool{}
	for _, t := range list {
		builtinNames[t.Name] = true
	}

	entries, err := os.ReadDir(a.tplDir)
	if err == nil {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
				continue
			}
			names = append(names, e.Name())
		}
		sort.Strings(names)
		for _, name := range names {
			b, err := os.ReadFile(filepath.Join(a.tplDir, name))
			if err != nil {
				continue
			}
			var t Template
			if err := json.Unmarshal(b, &t); err != nil {
				a.appendLog("SYS", "模板解析失败："+name+" · "+err.Error())
				continue
			}
			if t.Name == "" {
				t.Name = strings.TrimSuffix(name, ".json")
			}
			t.Builtin = false
			if builtinNames[t.Name] {
				continue // 内置模板优先，避免本地文件覆盖
			}
			normalizeTemplate(&t)
			list = append(list, t)
		}
	}

	a.mu.Lock()
	a.tpls = list
	a.mu.Unlock()
}

func normalizeTemplate(t *Template) {
	if t.Mode == "" {
		t.Mode = "all"
	}
	if t.Domain == "" {
		t.Domain = "all"
	}
	if t.Par <= 0 {
		t.Par = 4
	}
	if t.Timeout <= 0 {
		t.Timeout = 15000
	}
	if t.Sw == nil {
		t.Sw = map[string]bool{}
	}
	for _, k := range swKeys {
		if _, ok := t.Sw[k]; !ok {
			t.Sw[k] = false
		}
	}
}

// templateList 返回模板副本（JSON 序列化用）。
func (a *App) templateList() []Template {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Template, len(a.tpls))
	copy(out, a.tpls)
	return out
}

func (a *App) findTemplate(name string) (Template, bool) {
	for _, t := range a.templateList() {
		if t.Name == name {
			return t, true
		}
	}
	return Template{}, false
}

// safeTemplateFile 把模板名转成安全文件名，拒绝路径穿越。
func safeTemplateFile(dir, name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" {
		return "", fmt.Errorf("模板名称不能为空")
	}
	if strings.ContainsAny(n, `/\:*?"<>|`) || n == "." || n == ".." {
		return "", fmt.Errorf("模板名称不能包含 \\ / : * ? \" < > | 等字符")
	}
	return filepath.Join(dir, n+".json"), nil
}

// saveTemplate 新建或覆盖自定义模板并写盘。
func (a *App) saveTemplate(t Template) (Template, error) {
	name := strings.TrimSpace(t.Name)
	if name == "" {
		return Template{}, fmt.Errorf("模板名称不能为空")
	}
	for _, b := range builtinTemplates() {
		if b.Name == name {
			return Template{}, fmt.Errorf("「%s」是内置模板，请换个名称", name)
		}
	}
	path, err := safeTemplateFile(a.tplDir, name)
	if err != nil {
		return Template{}, err
	}
	if err := os.MkdirAll(a.tplDir, 0o755); err != nil {
		return Template{}, fmt.Errorf("模板目录不可写：%w", err)
	}

	t.Name = name
	t.Builtin = false
	t.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	normalizeTemplate(&t)

	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return Template{}, err
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		return Template{}, fmt.Errorf("写入模板失败：%w", err)
	}

	// 更新内存列表
	a.mu.Lock()
	replaced := false
	for i := range a.tpls {
		if a.tpls[i].Name == name {
			a.tpls[i] = t
			replaced = true
			break
		}
	}
	if !replaced {
		a.tpls = append(a.tpls, t)
	}
	a.mu.Unlock()

	a.appendLog("TPL", fmt.Sprintf("已保存模板「%s」→ templates/%s.json", name, name))
	return t, nil
}

// deleteTemplate 删除自定义模板；内置模板不可删。
func (a *App) deleteTemplate(name string) error {
	for _, b := range builtinTemplates() {
		if b.Name == name {
			return fmt.Errorf("「%s」是内置模板，不可删除", name)
		}
	}
	path, err := safeTemplateFile(a.tplDir, name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("模板「%s」不存在", name)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("删除失败：%w", err)
	}
	a.mu.Lock()
	out := a.tpls[:0]
	for _, t := range a.tpls {
		if t.Name != name {
			out = append(out, t)
		}
	}
	a.tpls = out
	a.mu.Unlock()
	a.appendLog("TPL", fmt.Sprintf("已删除模板「%s」", name))
	return nil
}
