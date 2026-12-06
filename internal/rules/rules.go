// Package rules 从外部文件加载测试规则，让用例可编辑而无需重新编译 exe。
//
// 规则文件放在 exe 同目录的 rules/ 下，每次运行前重新读取，改完即生效。
package rules

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type File struct {
	Domain string `json:"domain"`
	Title  string `json:"title"`
	Cases  []Case `json:"cases"`
}

type Case struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Level string `json:"level"`
	Kind  string `json:"kind"`
	// Destructive 标记会产生真实写操作（如创建 / 删除账号）的用例，
	// 开启「跳过破坏性用例」时整体跳过。
	Destructive bool   `json:"destructive,omitempty"`
	Steps       []Step `json:"steps"`
	// Cleanup 仅在该用例失败时执行，用于回收中途创建的数据。
	Cleanup []Step `json:"cleanup,omitempty"`
	// Domain 由所在文件填充，不从用例里读。
	Domain string `json:"-"`
}

type Step struct {
	Name    string  `json:"name,omitempty"`
	Request Request `json:"request"`
	// ADB 非空表示该步骤走设备通道（adb -s <serial> shell <cmd>），与 Request 二选一。
	ADB    *ADBStep          `json:"adb,omitempty"`
	Save   map[string]string `json:"save,omitempty"`
	Assert []Assert          `json:"assert,omitempty"`
}

// ADBStep 是一步设备侧操作：把 shell 输出作为断言对象。
type ADBStep struct {
	Shell string `json:"shell"`
	// Timeout 单步超时秒数，默认 15。
	Timeout int `json:"timeout,omitempty"`
}

type Request struct {
	Method string            `json:"method"`
	Path   string            `json:"path"`
	Query  map[string]string `json:"query,omitempty"`
	Body   any               `json:"body,omitempty"`
	// Auth 为空表示携带登录令牌；"none" 表示刻意不带令牌，用于验证未授权拒绝。
	Auth string `json:"auth,omitempty"`
	// ExpectStatus 非 0 时表示"期望返回该状态码"，用于验证删除后资源确实查不到等负向场景。
	ExpectStatus int `json:"expectStatus,omitempty"`
}

type Assert struct {
	Path  string `json:"path"`
	Op    string `json:"op"`
	Value any    `json:"value,omitempty"`
	Msg   string `json:"msg,omitempty"`
}

// LoadDir 读取目录下所有 *.json 规则文件，按文件名排序。
func LoadDir(dir string) ([]File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)

	files := make([]File, 0, len(names))
	for _, name := range names {
		p := filepath.Join(dir, name)
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("读取 %s 失败: %w", name, err)
		}
		var f File
		if err := json.Unmarshal(b, &f); err != nil {
			return nil, fmt.Errorf("%s 解析失败: %w", name, err)
		}
		if f.Domain == "" {
			f.Domain = strings.TrimSuffix(name, filepath.Ext(name))
		}
		for i := range f.Cases {
			f.Cases[i].Domain = f.Domain
			if f.Cases[i].Kind == "" {
				f.Cases[i].Kind = "API"
			}
			if f.Cases[i].Level == "" {
				f.Cases[i].Level = "P1"
			}
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("目录 %s 下没有规则文件", dir)
	}
	return files, nil
}

// All 展平为用例列表。
func All(files []File) []Case {
	var out []Case
	for _, f := range files {
		out = append(out, f.Cases...)
	}
	return out
}

// CountByDomain 统计各域用例数。
func CountByDomain(files []File) map[string]int {
	m := map[string]int{}
	for _, f := range files {
		for range f.Cases {
			m[f.Domain]++
		}
	}
	return m
}
