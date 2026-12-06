#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""驱动 UniTest 窗口：按文本找按钮并点击。"""
import ctypes
import ctypes.wintypes as wt
import subprocess
import sys
import time

try:
    ctypes.windll.shcore.SetProcessDpiAwareness(2)
except Exception:
    ctypes.windll.user32.SetProcessDPIAware()

u = ctypes.windll.user32
CB = ctypes.WINFUNCTYPE(wt.BOOL, wt.HWND, wt.LPARAM)


def pid_of():
    out = subprocess.check_output(
        ["tasklist", "/FI", "IMAGENAME eq UniTest.exe", "/FO", "CSV"],
        stderr=subprocess.DEVNULL).decode("gbk", "ignore")
    lines = out.strip().splitlines()
    return int(lines[1].split(",")[1].strip('"')) if len(lines) > 1 else 0


def main_window(pid, prefix="UniTest"):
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
    return found[0] if found else 0


def find_button(parent, text):
    hits = []

    def cb(h, l):
        b = ctypes.create_unicode_buffer(128)
        u.GetWindowTextW(h, b, 128)
        cls = ctypes.create_unicode_buffer(64)
        u.GetClassNameW(h, cls, 64)
        if cls.value == "Button" and b.value == text:
            hits.append(h)
        return True

    u.EnumChildWindows(parent, CB(cb), 0)
    return hits[0] if hits else 0


def click(hwnd):
    u.SendMessageW(hwnd, 0x00F5, 0, 0)  # BM_CLICK


if __name__ == "__main__":
    text = sys.argv[1] if len(sys.argv) > 1 else "运行用例"
    wait = float(sys.argv[2]) if len(sys.argv) > 2 else 0
    pid = pid_of()
    if not pid:
        print("NO_PROCESS")
        sys.exit(1)
    mw = main_window(pid)
    if not mw:
        print("NO_WINDOW")
        sys.exit(1)
    u.ShowWindow(mw, 9)
    btn = find_button(mw, text)
    if not btn:
        print("NO_BUTTON", text)
        sys.exit(1)
    click(btn)
    print("clicked", text)
    if wait:
        time.sleep(wait)
