//go:build windows

package adbx

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// hideWindow 让 adb 子进程不弹出控制台黑框。
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}
