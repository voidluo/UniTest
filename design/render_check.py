#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""渲染效果图并收集运行时错误。"""
import json
import os
from playwright.sync_api import sync_playwright

CHROME = r"C:\Program Files\Google\Chrome\Application\chrome.exe"
SRC = "file:///D:/program/UniTest/design/mockup.html"
OUT = r"D:/program/UniTest/design/mockup.png"

report = {"page_errors": [], "console_errors": [], "failed_requests": []}
browser = None
try:
    with sync_playwright() as p:
        kw = {"headless": True}
        if os.path.exists(CHROME):
            kw["executable_path"] = CHROME
        browser = p.chromium.launch(**kw)
        page = browser.new_page(viewport={"width": 1320, "height": 980}, device_scale_factor=2)
        page.on("pageerror", lambda e: report["page_errors"].append(str(e)))
        page.on("console", lambda m: report["console_errors"].append(m.text) if m.type == "error" else None)
        page.on("requestfailed", lambda r: report["failed_requests"].append(r.url))
        page.goto(SRC, wait_until="load", timeout=20000)
        page.wait_for_timeout(500)
        page.screenshot(path=OUT, full_page=True)
        report["size"] = page.evaluate("() => [document.body.scrollWidth, document.body.scrollHeight]")
finally:
    if browser is not None:
        try:
            browser.close()
        except Exception:
            pass

print(json.dumps(report, ensure_ascii=False, indent=2))
