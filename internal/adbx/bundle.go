//go:build windows

package adbx

// 内置 platform-tools 最小运行集（adb.exe + 两个 USB 驱动 DLL），
// 首次运行时释放到本地缓存，保证拿到 exe 就能用，无需单独装 SDK。
import (
	"archive/zip"
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

//go:embed assets/platform-tools.zip
var platformToolsZip []byte

// ensureEmbedded 释放内置 platform-tools，返回 adb.exe 路径。
func ensureEmbedded() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	binDir := filepath.Join(base, "UniTest", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", fmt.Errorf("创建缓存目录失败: %w", err)
	}

	adbPath := filepath.Join(binDir, "adb.exe")
	if nonEmptyFile(adbPath) {
		return adbPath, nil
	}

	zr, err := zip.NewReader(bytes.NewReader(platformToolsZip), int64(len(platformToolsZip)))
	if err != nil {
		return "", fmt.Errorf("读取内置 platform-tools 失败: %w", err)
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		target := filepath.Join(binDir, filepath.Base(f.Name))
		if nonEmptyFile(target) {
			continue // adb server 正在使用时无法覆盖，已有文件即可
		}
		if err := extractFile(f, target); err != nil {
			if nonEmptyFile(target) {
				continue
			}
			return "", fmt.Errorf("释放 %s 失败: %w", f.Name, err)
		}
	}
	if !nonEmptyFile(adbPath) {
		return "", fmt.Errorf("内置 platform-tools 缺失 adb.exe")
	}
	return adbPath, nil
}

func extractFile(f *zip.File, target string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func nonEmptyFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Size() > 0
}
