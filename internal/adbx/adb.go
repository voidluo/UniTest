//go:build windows

// Package adbx 封装 ADB 通道：定位 / 释放 adb 可执行文件、无黑框执行命令、采集设备状态。
//
// 参考了 dopo（同作者 MDM 提权工具）的工程做法：优先复用已有 adb，失败再退回系统 PATH，
// 所有子进程都不弹黑框，标准输出与错误输出合并清洗后再返回。
package adbx

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Runner 持有 adb 可执行文件路径，并发安全。
type Runner struct {
	mu   sync.RWMutex
	path string
}

// Locate 依次尝试：显式指定 → 程序同目录 platform-tools → 本地缓存 → 系统 PATH。
func Locate(custom string) (*Runner, error) {
	r := &Runner{}
	if p := strings.TrimSpace(custom); p != "" {
		if _, err := os.Stat(p); err == nil {
			r.path = p
			return r, nil
		}
	}

	var candidates []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "platform-tools", "adb.exe"),
			filepath.Join(dir, "adb.exe"),
			filepath.Join(dir, "..", "platform-tools", "adb.exe"),
		)
	}
	if cache, err := os.UserCacheDir(); err == nil && cache != "" {
		candidates = append(candidates, filepath.Join(cache, "UniTest", "bin", "adb.exe"))
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			r.path = filepath.Clean(c)
			return r, nil
		}
	}

	// 退回内置 platform-tools：首次运行释放到本地缓存，保证零安装可用。
	if p, err := ensureEmbedded(); err == nil {
		r.path = p
		return r, nil
	}

	if p, err := exec.LookPath("adb"); err == nil {
		r.path = p
		return r, nil
	}
	return nil, fmt.Errorf("未找到 adb，且内置 platform-tools 释放失败。可把 platform-tools 目录放到程序同目录后重试")
}

// Path 返回当前使用的 adb 路径。
func (r *Runner) Path() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.path
}

// Available 判断 adb 是否可执行。
func (r *Runner) Available() bool {
	p := r.Path()
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// Exec 执行 adb 命令，返回合并后的输出。
func (r *Runner) Exec(ctx context.Context, args ...string) (string, error) {
	p := r.Path()
	if p == "" {
		return "", fmt.Errorf("adb 路径为空")
	}
	cmd := exec.CommandContext(ctx, p, args...)
	hideWindow(cmd)

	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb

	err := cmd.Run()
	stdout := strings.TrimSpace(normalizeCRLF(out.String()))
	stderr := strings.TrimSpace(normalizeCRLF(errb.String()))

	combined := stdout
	if stderr != "" {
		if combined != "" {
			combined += "\n"
		}
		combined += stderr
	}
	if err != nil {
		if combined != "" {
			return combined, fmt.Errorf("%s (%w)", firstLine(combined), err)
		}
		return "", err
	}
	return combined, nil
}

// Shell 在指定设备上执行 shell 命令。
func (r *Runner) Shell(ctx context.Context, serial string, shellCmd string) (string, error) {
	args := []string{}
	if serial != "" {
		args = append(args, "-s", serial)
	}
	args = append(args, "shell", shellCmd)
	return r.Exec(ctx, args...)
}

// Version 返回 adb 版本首行。
func (r *Runner) Version(ctx context.Context) (string, error) {
	out, err := r.Exec(ctx, "version")
	if err != nil {
		return out, err
	}
	return firstLine(out), nil
}

// RawDevices 返回 `adb devices -l` 的原始输出，便于排障展示。
func (r *Runner) RawDevices(ctx context.Context) (string, error) {
	return r.Exec(ctx, "devices", "-l")
}

// StartServer 确保 adb server 已启动。
func (r *Runner) StartServer(ctx context.Context) error {
	_, err := r.Exec(ctx, "start-server")
	return err
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func normalizeCRLF(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

// withTimeout 是给内部调用用的便捷包装。
func withTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		d = 6 * time.Second
	}
	return context.WithTimeout(parent, d)
}
