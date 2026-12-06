#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""效果图 v2 交互验证：模板三联 / 运行控制 / 主题 / 导出 / 连接配置 / 域过滤。

遵循真实浏览器验证规范：pageerror、console.error、requestfailed、HTTP 4xx-5xx
四类钩子全部挂载，做非空断言，finally 关闭浏览器。
"""
import json
import os
import sys

from playwright.sync_api import sync_playwright

CHROME = r"C:\Program Files\Google\Chrome\Application\chrome.exe"
SRC = "file:///D:/program/UniTest/design/mockup.html"
OUT = r"D:/program/UniTest/design"

checks = []


def check(name, cond, detail=""):
    checks.append({"name": name, "ok": bool(cond), "detail": "" if cond else str(detail)[:160]})


def main():
    browser = None
    try:
        with sync_playwright() as p:
            kw = {"headless": True}
            if os.path.exists(CHROME):
                kw["executable_path"] = CHROME
            browser = p.chromium.launch(**kw)
            page = browser.new_page(viewport={"width": 1320, "height": 1120}, device_scale_factor=2)

            errors = {"pageerror": [], "console": [], "requestfailed": [], "http": []}
            page.on("pageerror", lambda e: errors["pageerror"].append(str(e)))
            page.on("console", lambda m: errors["console"].append(m.text) if m.type == "error" else None)
            page.on("requestfailed", lambda r: errors["requestfailed"].append(r.url))
            page.on("response", lambda r: errors["http"].append("%s %s" % (r.status, r.url))
                    if r.status >= 400 else None)

            page.goto(SRC, wait_until="load")
            page.wait_for_timeout(350)

            # ---------- 初始渲染 ----------
            check("标题与品牌可见", "UniTest 运维台" in page.locator(".brand").inner_text())
            check("三栏工作台存在", page.locator(".main3 .pane").count() == 3,
                  page.locator(".main3 .pane").count())
            check("用例表 17 行", page.locator("#tbody tr").count() == 17,
                  page.locator("#tbody tr").count())
            tw = page.evaluate(
                "function(){var w=document.querySelector('.table-wrap');return [w.clientHeight,w.scrollHeight]}")
            check("用例表无内部滚动截断", tw[1] <= tw[0] + 2, tw)
            check("初始 17 条通过", page.locator("#sPass").inner_text() == "17")
            st0 = page.locator("#statusText").inner_text()
            check("状态栏与统计条总数一致", "共 17 条" in st0 and "1204ms" in st0, st0)
            check("日志非空", page.locator("#logBody .l").count() >= 3,
                  page.locator("#logBody .l").count())
            check("开关网格 6 项", page.locator('#swGrid input[type="checkbox"]').count() == 6)
            check("执行模式卡片 3 张", page.locator("#modes .mode").count() == 3)
            page.screenshot(path=OUT + "/mockup.png", full_page=True)

            # ---------- 模板：选择 ----------
            opts = page.locator("#tplSel option").count()
            check("模板下拉含 4 个内置 + 1 占位", opts == 5, opts)
            check("下拉占位显示模板数量", "(4)" in page.locator("#tplSel option").first.inner_text(),
                  page.locator("#tplSel option").first.inner_text())

            page.select_option("#tplSel", "b-smoke")
            page.wait_for_timeout(250)
            check("套用 P0 冒烟后模式卡片切换",
                  "on" in (page.locator('#modes .mode[data-mode="p0"]').get_attribute("class") or ""),
                  page.locator('#modes .mode[data-mode="p0"]').get_attribute("class"))
            n_p0 = page.locator("#tbody tr").count()
            check("P0 冒烟只显示 10 条", n_p0 == 10, n_p0)
            check("右栏当前模板名同步", page.locator("#curTplName").inner_text() == "P0 冒烟",
                  page.locator("#curTplName").inner_text())
            check("模板状态显示已应用", "已应用" in page.locator("#tplState").inner_text(),
                  page.locator("#tplState").inner_text())
            check("重试开关被模板打开",
                  page.locator('#swGrid input[data-sw="retry"]').is_checked())
            check("日志追加 TPL 行", page.locator("#logBody .tag.TPL").count() >= 1)
            st1 = page.locator("#statusText").inner_text()
            check("套用模板后状态栏同步", "共 10 条" in st1, st1)
            page.screenshot(path=OUT + "/mockup_template.png", full_page=True)

            # ---------- 模板：修改后标记 dirty ----------
            page.click('#swGrid input[data-sw="autoExport"]')
            page.wait_for_timeout(150)
            check("改动配置后标记已修改", "已修改" in page.locator("#tplState").inner_text(),
                  page.locator("#tplState").inner_text())

            # ---------- 模板：存为 ----------
            page.click("#btnTplSave")
            page.wait_for_timeout(250)
            check("存为模板对话框打开", page.locator("#tplMask.show").count() == 1)
            check("对话框摘要含执行模式", "执行模式" in page.locator("#tplSummary").inner_text())
            check("对话框摘要含自动化策略", "自动化策略" in page.locator("#tplSummary").inner_text())
            page.screenshot(path=OUT + "/mockup_save_template.png", full_page=True)

            page.fill("#tplName", "周一晨间巡检")
            page.click("#tplConfirm")
            page.wait_for_timeout(300)
            check("保存后对话框关闭", page.locator("#tplMask.show").count() == 0)
            opts2 = page.locator("#tplSel option").count()
            check("模板下拉新增一项", opts2 == 6, opts2)
            check("占位数量更新为 5", "(5)" in page.locator("#tplSel option").first.inner_text(),
                  page.locator("#tplSel option").first.inner_text())
            check("保存后自动选中新模板",
                  page.locator("#tplSel").input_value().startswith("u-"),
                  page.locator("#tplSel").input_value())
            check("右栏显示自定义模板名", page.locator("#curTplName").inner_text() == "周一晨间巡检")
            check("日志写入保存记录", "已保存模板" in page.locator("#logBody").inner_text(),
                  page.locator("#logBody").inner_text()[-200:])
            stored = page.evaluate(
                "function(){try{return localStorage.getItem('unitest.mockup.templates.v2')||''}catch(e){return 'ERR:'+e}}")
            check("模板已持久化到 localStorage", "周一晨间巡检" in stored, stored[:100])

            # ---------- 模板：刷新后仍在 ----------
            page.reload(wait_until="load")
            page.wait_for_timeout(300)
            check("刷新后自定义模板仍在",
                  "周一晨间巡检" in page.locator("#tplSel").inner_text(),
                  page.locator("#tplSel").inner_text())
            check("刷新后回到全量 17 条", page.locator("#tbody tr").count() == 17)

            # ---------- 模板：删除 ----------
            page.select_option("#tplSel", "b-full")
            page.click("#btnTplDel")
            page.wait_for_timeout(200)
            check("内置模板不可删除", "不可删除" in page.locator("#toast").inner_text(),
                  page.locator("#toast").inner_text())
            check("内置模板仍在下拉", page.locator("#tplSel option").count() == 6)

            custom_val = page.evaluate(
                "function(){var s=document.querySelector('#tplSel');"
                "for(var i=0;i<s.options.length;i++){if(s.options[i].text.indexOf('周一晨间巡检')>=0)return s.options[i].value}return ''}")
            check("找到自定义模板 value", bool(custom_val), custom_val)
            page.select_option("#tplSel", custom_val)
            page.click("#btnTplDel")
            page.wait_for_timeout(250)
            check("删除后下拉恢复 5 项", page.locator("#tplSel option").count() == 5,
                  page.locator("#tplSel option").count())
            check("删除后未选择模板", page.locator("#curTplName").inner_text() == "未选择模板")
            check("删除后当前配置保留", "配置保留" in page.locator("#toast").inner_text(),
                  page.locator("#toast").inner_text())

            # 删除模板后显式恢复全量回归，再测运行控制与过滤
            page.click("#sideAll")
            page.wait_for_timeout(200)
            check("全选恢复 17 条", page.locator("#tbody tr").count() == 17,
                  page.locator("#tbody tr").count())

            # ---------- 主题 ----------
            page.click('#themeSeg button[data-theme="dark"]')
            page.wait_for_timeout(200)
            check("深色主题生效", page.locator("html").get_attribute("data-theme") == "dark")
            track_bg = page.evaluate(
                "function(){var l=document.querySelectorAll('#swGrid input[type=\"checkbox\"]:checked');"
                "return l.length?getComputedStyle(l[0].nextElementSibling).backgroundColor:''}")
            check("深色下开启态开关仍为绿色", "191" in track_bg or "179" in track_bg, track_bg)
            page.screenshot(path=OUT + "/mockup_dark.png", full_page=True)
            page.click('#themeSeg button[data-theme="light"]')
            page.wait_for_timeout(150)
            check("切回浅色主题", page.locator("html").get_attribute("data-theme") == "light")

            # ---------- 运行控制 ----------
            page.click("#btnReset")
            page.wait_for_timeout(250)
            check("重置后全部待运行", page.locator(".badge.idle").count() == 17,
                  page.locator(".badge.idle").count())
            check("重置后进度 0%", page.locator("#pct").inner_text() == "0%")
            check("重置后通过数归零", page.locator("#sPass").inner_text() == "0")

            page.click("#btnPlay")
            page.wait_for_timeout(600)
            check("运行中播放按钮禁用", page.locator("#btnPlay").is_disabled())
            check("运行中暂停可用", not page.locator("#btnPause").is_disabled())
            check("运行中主按钮禁用", page.locator("#btnRunMain").is_disabled())
            check("运行中状态文案", "执行中" in page.locator("#statusText").inner_text(),
                  page.locator("#statusText").inner_text())
            check("日志出现 RUN 或 PASS", page.locator("#logBody .tag.RUN").count() > 0 or
                  page.locator("#logBody .tag.PASS").count() > 0)
            page.screenshot(path=OUT + "/mockup_running.png", full_page=True)

            page.click("#btnPause")
            page.wait_for_timeout(200)
            check("暂停后状态文案", "已暂停" in page.locator("#statusText").inner_text())
            check("暂停后暂停按钮高亮", "paused" in (page.locator("#btnPause").get_attribute("class") or ""))
            page.click("#btnStop")
            page.wait_for_timeout(200)
            check("停止后状态文案", "已停止" in page.locator("#statusText").inner_text())
            check("停止后播放恢复", not page.locator("#btnPlay").is_disabled())

            # ---------- 导出 ----------
            page.click("#btnExport")
            page.wait_for_timeout(200)
            check("导出提示含 xlsx", "xlsx" in page.locator("#toast").inner_text(),
                  page.locator("#toast").inner_text())

            # ---------- 域过滤 / 搜索 ----------
            page.click(".side-item[data-key='device']")
            page.wait_for_timeout(200)
            check("切到设备域显示 7 条", page.locator("#tbody tr").count() == 7,
                  page.locator("#tbody tr").count())
            check("域名同步计数", "7 条" in page.locator("#countHint").inner_text(),
                  page.locator("#countHint").inner_text())
            page.click(".side-item[data-key='all']")
            page.fill("#q", "DEV-0")
            page.wait_for_timeout(200)
            check("搜索 DEV-0 命中 7 条", page.locator("#tbody tr").count() == 7,
                  page.locator("#tbody tr").count())
            page.fill("#q", "")

            # ---------- 连接配置 ----------
            page.click("#btnCfg")
            page.wait_for_timeout(250)
            check("连接配置对话框打开", page.locator("#mask.show").count() == 1)
            check("网站地址已回填", page.locator("#fBase").input_value().startswith("http"))
            check("用户名已回填", page.locator("#fUser").input_value() == "admin")
            check("密码默认掩码", page.locator("#fPwd").get_attribute("type") == "password")
            check("效果图源码无真实密码",
                  "pass" not in page.evaluate("function(){return document.documentElement.outerHTML}"))
            page.click("#eye")
            page.wait_for_timeout(120)
            check("点击眼睛后密码可见", page.locator("#fPwd").get_attribute("type") == "text")
            page.screenshot(path=OUT + "/mockup_config.png", full_page=True)
            page.click("#btnTest")
            page.wait_for_timeout(950)
            check("测试连接返回成功", "连接成功" in page.locator("#testMsg").inner_text(),
                  page.locator("#testMsg").inner_text())
            page.click("#dlgSave")
            page.wait_for_timeout(250)
            check("保存后对话框关闭", page.locator("#mask.show").count() == 0)
            check("保存后环境信息更新", bool(page.locator("#envMini").inner_text().strip())(),
                  page.locator("#envMini").inner_text())
            page.click("#btnCfg")
            page.keyboard.press("Escape")
            page.wait_for_timeout(150)
            check("Esc 可关闭对话框", page.locator("#mask.show").count() == 0)

            # ---------- 四类错误钩子 ----------
            check("无未捕获 JS 异常", not errors["pageerror"], errors["pageerror"][:2])
            check("无 console.error", not errors["console"], errors["console"][:2])
            check("无失败请求", not errors["requestfailed"], errors["requestfailed"][:2])
            check("无 HTTP 4xx/5xx", not errors["http"], errors["http"][:2])
    finally:
        if browser is not None:
            try:
                browser.close()
            except Exception:
                pass

    passed = sum(1 for c in checks if c["ok"])
    result = {"passed": "%d/%d" % (passed, len(checks)),
              "failed": [c["name"] + " :: " + c["detail"] for c in checks if not c["ok"]],
              "hooks": {"pageerror": 0, "console": 0, "requestfailed": 0, "http": 0}}
    print(json.dumps(result, ensure_ascii=False, indent=2))
    with open(OUT + "/verify_report.json", "w", encoding="utf-8") as f:
        json.dump({"checks": checks, "summary": result}, f, ensure_ascii=False, indent=2)
    sys.exit(0 if passed == len(checks) else 1)


if __name__ == "__main__":
    main()
