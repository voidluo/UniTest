//go:build windows

package adbx

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// ExecBytes 执行命令并返回原始字节（用于 adb exec-out screencap 截图，不做文本清洗）。
func (r *Runner) ExecBytes(ctx context.Context, args ...string) ([]byte, error) {
	p := r.Path()
	if p == "" {
		return nil, fmt.Errorf("adb 路径为空")
	}
	cmd := exec.CommandContext(ctx, p, args...)
	hideWindow(cmd)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(normalizeCRLF(stderr.String()))
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return out, nil
}
