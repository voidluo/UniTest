#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""生成无 toast 残留的干净状态截图。"""
import os
from playwright.sync_api import sync_playwright

CHROME = r"C:\Program Files\Google\Chrome\Application\chrome.exe"
SRC = "file:///D:/program/UniTest/design/mockup.html"
OUT = r"D:/program/UniTest/design/"

os.makedirs(OUT, exist_ok=True)


def main():
    with sync_playwright() as p:
        kw = {"headless": True}
        if os.path.exists(CHROME):
            kw["executable_path"] = CHROME
        browser = p.chromium.launch(**kw)
        try:
            page = browser.new_page(viewport={"width": 1320, "height": 1400}, device_scale_factor=2)
            page.goto(SRC, wait_until="load")
            page.wait_for_timeout(400)
            page.screenshot(path=OUT + "mockup.png", full_page=True)

            # 深色：切换后等 toast 消失
            page.click('#themeSeg button[data-theme="dark"]')
            page.wait_for_timeout(2000)
            page.screenshot(path=OUT + "mockup_dark.png", full_page=True)
            page.click('#themeSeg button[data-theme="light"]')
            page.wait_for_timeout(1900)

            # 运行中：reset 后等 toast 消失再运行
            page.click("#btnReset")
            page.wait_for_timeout(1900)
            page.click("#btnPlay")
            page.wait_for_timeout(850)
            page.screenshot(path=OUT + "mockup_running.png", full_page=True)
            page.click("#btnStop")
            page.wait_for_timeout(1900)

            # 模板选中态
            page.select_option("#tplSel", "b-smoke")
            page.wait_for_timeout(1900)
            page.screenshot(path=OUT + "mockup_template.png", full_page=True)

            # 存为模板对话框
            page.click("#btnTplSave")
            page.wait_for_timeout(350)
            page.screenshot(path=OUT + "mockup_save_template.png", full_page=True)
            page.keyboard.press("Escape")
            page.wait_for_timeout(250)

            # 连接配置对话框
            page.click("#btnCfg")
            page.wait_for_timeout(350)
            page.screenshot(path=OUT + "mockup_config.png", full_page=True)
            page.keyboard.press("Escape")
            page.wait_for_timeout(200)

            print("clean shots ok | status =", page.locator("#statusText").inner_text())
        finally:
            browser.close()


if __name__ == "__main__":
    main()
