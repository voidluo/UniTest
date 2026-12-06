//go:build windows

package main

// 原生消息框：WebView2 不可用等启动期错误无法用界面提示时兜底。
import (
	"errors"
	"syscall"
	"unsafe"
)

var (
	user32DLL      = syscall.NewLazyDLL("user32.dll")
	procMessageBox = user32DLL.NewProc("MessageBoxW")
	procSPI        = user32DLL.NewProc("SystemParametersInfoW")
	procMetrics    = user32DLL.NewProc("GetSystemMetrics")
	shell32DLL     = syscall.NewLazyDLL("shell32.dll")
	procShellExec  = shell32DLL.NewProc("ShellExecuteW")
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

// workArea 返回主屏可用工作区（已排除任务栏），用于把窗口限制在屏幕内。
func workArea() (int, int) {
	r := winRect{}
	// SPI_GETWORKAREA = 0x0030
	if ret, _, _ := procSPI.Call(0x0030, 0, uintptr(unsafe.Pointer(&r)), 0); ret != 0 {
		if w, h := int(r.Right-r.Left), int(r.Bottom-r.Top); w > 0 && h > 0 {
			return w, h
		}
	}
	// 退回整屏尺寸
	cw, _, _ := procMetrics.Call(0) // SM_CXSCREEN
	ch, _, _ := procMetrics.Call(1) // SM_CYSCREEN
	return int(cw), int(ch)
}

const mbIconError = 0x00000010

func nativeMsgBox(title, text string) {
	t, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	c, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	_, _, _ = procMessageBox.Call(0,
		uintptr(unsafe.Pointer(t)),
		uintptr(unsafe.Pointer(c)),
		uintptr(mbIconError))
}

const (
	gwlpWndProc     = ^uintptr(3) // GWLP_WNDPROC = -4
	wmGetMinMaxInfo = 0x0024
)

type winPoint struct{ X, Y int32 }

type minMaxInfo struct {
	ptReserved     winPoint
	ptMaxSize      winPoint
	ptMaxPosition  winPoint
	ptMinTrackSize winPoint
	ptMaxTrackSize winPoint
}

var (
	procSetWindowLongPtr = user32DLL.NewProc("SetWindowLongPtrW")
	procCallWindowProc   = user32DLL.NewProc("CallWindowProcW")
	oldWndProc           uintptr
	minTrackW, minTrackH int32
)

// installMinTrackSize 通过子类化窗口过程拦截 WM_GETMINMAXINFO，
// 阻止用户把窗口拖得过小导致界面挤压变形。
func installMinTrackSize(hwnd uintptr, w, h int32) {
	minTrackW, minTrackH = w, h
	cb := syscall.NewCallback(func(hw, msg, wp, lp uintptr) uintptr {
		if msg == wmGetMinMaxInfo {
			mmi := (*minMaxInfo)(unsafe.Pointer(lp))
			if mmi.ptMinTrackSize.X < minTrackW {
				mmi.ptMinTrackSize.X = minTrackW
			}
			if mmi.ptMinTrackSize.Y < minTrackH {
				mmi.ptMinTrackSize.Y = minTrackH
			}
			return 0
		}
		r, _, _ := procCallWindowProc.Call(oldWndProc, hw, msg, wp, lp)
		return r
	})
	prev, _, _ := procSetWindowLongPtr.Call(hwnd, gwlpWndProc, cb)
	if prev != 0 {
		oldWndProc = prev
	}
}

// revealInExplorer 在资源管理器中打开指定目录。
func revealInExplorer(dir string) error {
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	ret, _, _ := procShellExec.Call(0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(target)),
		0, 0, uintptr(1)) // SW_SHOWNORMAL
	if ret <= 32 {
		return errors.New("打开目录失败，请手动前往：" + dir)
	}
	return nil
}
