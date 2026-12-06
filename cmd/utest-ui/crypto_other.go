//go:build !windows

package main

// 非 Windows 仅做编码混淆（不是加密），仅用于开发时跨平台编译验证。
import (
	"encoding/base64"
	"strings"
)

func secureStorage() bool { return false }

func sealSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	return "b64:" + base64.StdEncoding.EncodeToString([]byte(plain)), nil
}

func unsealSecret(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	if !strings.HasPrefix(enc, "b64:") {
		return enc, nil
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, "b64:"))
	if err != nil {
		return "", err
	}
	return string(b), nil
}
