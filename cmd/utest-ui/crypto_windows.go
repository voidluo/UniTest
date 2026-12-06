//go:build windows

package main

// Windows DPAPI：密文绑定当前 Windows 用户上下文，换账号无法解密。
// 纯 syscall 调用系统 DLL，不引入任何第三方依赖，保持单文件 exe。
import (
	"encoding/base64"
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

var (
	crypt32DLL        = syscall.NewLazyDLL("crypt32.dll")
	procProtectData   = crypt32DLL.NewProc("CryptProtectData")
	procUnprotectData = crypt32DLL.NewProc("CryptUnprotectData")
	kernel32DLL       = syscall.NewLazyDLL("kernel32.dll")
	procLocalFree     = kernel32DLL.NewProc("LocalFree")
)

func secureStorage() bool { return true }

func sealSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	data := []byte(plain)
	in := dataBlob{cbData: uint32(len(data)), pbData: &data[0]}
	var out dataBlob
	ret, _, callErr := procProtectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&out)))
	if ret == 0 {
		return "", fmt.Errorf("CryptProtectData: %w", callErr)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	if out.pbData == nil || out.cbData == 0 {
		return "", errors.New("DPAPI 返回空密文")
	}
	buf := append([]byte(nil), unsafe.Slice(out.pbData, int(out.cbData))...)
	return base64.StdEncoding.EncodeToString(buf), nil
}

func unsealSecret(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 {
		return "", nil
	}
	in := dataBlob{cbData: uint32(len(raw)), pbData: &raw[0]}
	var out dataBlob
	ret, _, callErr := procUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&out)))
	if ret == 0 {
		return "", fmt.Errorf("CryptUnprotectData: %w", callErr)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	if out.pbData == nil || out.cbData == 0 {
		return "", errors.New("DPAPI 返回空明文")
	}
	buf := append([]byte(nil), unsafe.Slice(out.pbData, int(out.cbData))...)
	return string(buf), nil
}
