#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""只截取目标进程窗口自身画面（PrintWindow），不抓屏幕，不受遮挡影响。"""
import ctypes
import ctypes.wintypes as wt
import struct
import subprocess
import sys

try:
    ctypes.windll.shcore.SetProcessDpiAwareness(2)
except Exception:
    ctypes.windll.user32.SetProcessDPIAware()

u = ctypes.windll.user32
g = ctypes.windll.gdi32


class BITMAPINFOHEADER(ctypes.Structure):
    _fields_ = [
        ("biSize", wt.DWORD), ("biWidth", wt.LONG), ("biHeight", wt.LONG),
        ("biPlanes", wt.WORD), ("biBitCount", wt.WORD), ("biCompression", wt.DWORD),
        ("biSizeImage", wt.DWORD), ("biXPelsPerMeter", wt.LONG), ("biYPelsPerMeter", wt.LONG),
        ("biClrUsed", wt.DWORD), ("biClrImportant", wt.DWORD),
    ]


def find_window(prefix="UniTest"):
    out = subprocess.check_output(
        ["tasklist", "/FI", "IMAGENAME eq UniTest.exe", "/FO", "CSV"],
        stderr=subprocess.DEVNULL).decode("gbk", "ignore")
    lines = out.strip().splitlines()
    if len(lines) < 2:
        return None
    pid = int(lines[1].split(",")[1].strip('"'))

    CB = ctypes.WINFUNCTYPE(wt.BOOL, wt.HWND, wt.LPARAM)
    found = []

    def cb(h, l):
        p = wt.DWORD()
        u.GetWindowThreadProcessId(h, ctypes.byref(p))
        if p.value == pid:
            b = ctypes.create_unicode_buffer(256)
            u.GetWindowTextW(h, b, 256)
            if b.value.startswith(prefix):
                found.append(h)
        return True

    u.EnumWindows(CB(cb), 0)
    return found[0] if found else None


def shot(hwnd, out_path):
    r = wt.RECT()
    u.GetWindowRect(hwnd, ctypes.byref(r))
    w, h = r.right - r.left, r.bottom - r.top
    if w <= 0 or h <= 0:
        raise RuntimeError("窗口尺寸异常: %dx%d" % (w, h))

    hdc = u.GetWindowDC(hwnd)
    mem = g.CreateCompatibleDC(hdc)
    bmp = g.CreateCompatibleBitmap(hdc, w, h)
    g.SelectObject(mem, bmp)
    ok = u.PrintWindow(hwnd, mem, 2)  # PW_RENDERFULLCONTENT

    bi = BITMAPINFOHEADER()
    bi.biSize = ctypes.sizeof(BITMAPINFOHEADER)
    bi.biWidth = w
    bi.biHeight = -h
    bi.biPlanes = 1
    bi.biBitCount = 32
    bi.biCompression = 0
    buf = ctypes.create_string_buffer(w * h * 4)
    g.GetDIBits(mem, bmp, 0, h, buf, ctypes.byref(bi), 0)

    g.DeleteObject(bmp)
    g.DeleteDC(mem)
    u.ReleaseDC(hwnd, hdc)

    header = struct.pack("<2sIHHI", b"BM", 54 + w * h * 4, 0, 0, 54)
    info = struct.pack("<IiiHHIIiiII", 40, w, -h, 1, 32, 0, w * h * 4, 0, 0, 0, 0)
    with open(out_path, "wb") as f:
        f.write(header + info + buf.raw)
    return ok, w, h


if __name__ == "__main__":
    hwnd = find_window()
    if not hwnd:
        print("NO_WINDOW")
        sys.exit(1)
    out = sys.argv[1] if len(sys.argv) > 1 else r"D:/program/UniTest/dist/ui_win.png"
    ok, w, h = shot(hwnd, out)
    print("hwnd", hwnd, "printwindow_ok", bool(ok), "size", w, h, "->", out)
