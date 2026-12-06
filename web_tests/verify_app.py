#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""UniTest 桌面版（WebView2）真实验证。

连接的是程序自身启动的本地服务（与窗口内同一份 HTML、同一 Edge 内核），
挂 pageerror / console.error / requestfailed / HTTP 4xx-5xx 四类钩子，
覆盖：真实执行、模板存取删、Excel 导出、暂停停止、连接配置。
"""
import json
import os
import sys
import zipfile

from playwright.sync_api import sync_playwright

CHROME = r"C:\Program Files\Google\Chrome\Application\chrome.exe"
URL = "http://127.0.0.1:17870/"
OUT = r"D:/program/UniTest/web_tests"
TPL_DIR = r"D:/program/UniTest/templates"

checks = []


def check(name, cond, detail=""):
    checks.append({"name": name, "ok": bool(cond), "detail": "" if cond else str(detail)[:200]})


def wait_done(page, limit=90):
    """等待执行结束，返回最终状态栏文本。"""
    for _ in range(limit):
        st = page.locator("#statusText").inner_text()
        if "完成" in st or "已停止" in st:
            return st
        page.wait_for_timeout(500)
    return page.locator("#statusText").inner_text()


def main():
    browser = None
    try:
        with sync_playwright() as p:
            kw = {"headless": True}
            if os.path.exists(CHROME):
                kw["executable_path"] = CHROME
            browser = p.chromium.launch(**kw)
            page = browser.new_page(viewport={"width": 1300, "height": 1000}, device_scale_factor=1.5)

            errors = {"pageerror": [], "console": [], "requestfailed": [], "http": []}
            page.on("pageerror", lambda e: errors["pageerror"].append(str(e)))
            page.on("console", lambda m: errors["console"].append(m.text) if m.type == "error" else None)
            page.on("requestfailed", lambda r: errors["requestfailed"].append(r.url))
            page.on("response", lambda r: errors["http"].append("%s %s" % (r.status, r.url))
                    if r.status >= 400 else None)

            page.goto(URL, wait_until="load")
            page.wait_for_timeout(1500)

            # ---------- 初始 ----------
            check("标题为产品名", page.title() == "UniTest · MDM 自动化测试", page.title())
            check("用例 17 行", page.locator("#tbody tr").count() == 17, page.locator("#tbody tr").count())
            check("测试域 6 项", page.locator("#sideList .side-item").count() == 6)
            check("全部为待运行", page.locator(".badge.idle").count() == 17, page.locator(".badge.idle").count())
            check("模板含 4 内置", page.locator("#tplSel option").count() == 5,
                  page.locator("#tplSel option").count())
            env_text = page.locator("#envMini").inner_text()
            check("环境信息已回填", bool(env_text.strip()) and "·" in env_text, env_text)
            check("诊断项 5 条", page.locator("#checkList .check-item").count() == 5)
            check("日志非空", page.locator("#logBody .l").count() >= 3)
            page.screenshot(path=OUT + "/app_initial.png", full_page=True)

            # ---------- 模板：选择 ----------
            page.select_option("#tplSel", "P0 冒烟")
            page.wait_for_timeout(700)
            n_p0 = page.locator("#tbody tr").count()
            check("套用 P0 冒烟显示 10 条", n_p0 == 10, n_p0)
            check("右栏模板名同步", page.locator("#curTplName").inner_text() == "P0 冒烟",
                  page.locator("#curTplName").inner_text())
            check("P0 模式卡片选中",
                  "on" in (page.locator('#modes .mode[data-mode="p0"]').get_attribute("class") or ""))
            check("重试开关被模板打开", page.locator('#swGrid input[data-sw="retry"]').is_checked())
            page.screenshot(path=OUT + "/app_template.png", full_page=True)

            # ---------- 模板：存为 ----------
            page.click("#btnTplSave")
            page.wait_for_timeout(400)
            check("存为模板对话框打开", page.locator("#tplMask.show").count() == 1)
            check("摘要含执行模式", "执行模式" in page.locator("#tplSummary").inner_text())
            page.fill("#tplName", "自动验证模板")
            page.click("#tplConfirm")
            page.wait_for_timeout(800)
            tpl_path = os.path.join(TPL_DIR, "自动验证模板.json")
            check("模板落盘 templates/*.json", os.path.exists(tpl_path), tpl_path)
            check("模板下拉新增一项", page.locator("#tplSel option").count() == 6,
                  page.locator("#tplSel option").count())
            if os.path.exists(tpl_path):
                with open(tpl_path, encoding="utf-8") as f:
                    tj = json.load(f)
                check("模板内容含 mode/par/sw", tj.get("mode") == "p0" and tj.get("par") == 1 and
                      isinstance(tj.get("sw"), dict), json.dumps(tj, ensure_ascii=False)[:120])
            page.screenshot(path=OUT + "/app_template_saved.png", full_page=True)

            # ---------- 模板：删除 ----------
            page.select_option("#tplSel", "全量回归")
            page.wait_for_timeout(300)
            page.click("#btnTplDel")
            page.wait_for_timeout(400)
            check("内置模板不可删", "不可删除" in page.locator("#toast").inner_text(),
                  page.locator("#toast").inner_text())
            page.select_option("#tplSel", "自动验证模板")
            page.wait_for_timeout(400)
            page.click("#btnTplDel")
            page.wait_for_timeout(800)
            check("自定义模板已删除", not os.path.exists(tpl_path), tpl_path)
            check("删除后下拉恢复 5 项", page.locator("#tplSel option").count() == 5,
                  page.locator("#tplSel option").count())

            # ---------- 恢复全量并真实执行 ----------
            page.click("#sideAll")
            page.wait_for_timeout(300)
            check("全选恢复 17 条", page.locator("#tbody tr").count() == 17,
                  page.locator("#tbody tr").count())
            page.click("#btnPlay")
            page.wait_for_timeout(600)
            check("运行中播放禁用", page.locator("#btnPlay").is_disabled())
            check("运行中暂停可用", not page.locator("#btnPause").is_disabled())
            check("日志出现 RUN", page.locator("#logBody .tag.RUN").count() > 0)
            page.screenshot(path=OUT + "/app_running.png", full_page=True)

            final = wait_done(page)
            check("执行结束有汇总", "完成" in final or "已停止" in final, final)
            npass = int(page.locator("#sPass").inner_text() or 0)
            nfail = int(page.locator("#sFail").inner_text() or 0)
            check("结果相加等于用例总数", npass + nfail == 17, "%d pass / %d fail" % (npass, nfail))
            check("至少一条真实通过", npass > 0, "%d pass / %d fail" % (npass, nfail))
            check("状态栏与统计一致", ("通过 %d" % npass) in final, final)
            page.screenshot(path=OUT + "/app_done.png", full_page=True)
            print("执行结果: pass=%d fail=%d | %s" % (npass, nfail, final))

            # ---------- 导出 Excel ----------
            page.click("#btnExport")
            page.wait_for_timeout(1500)
            exp_path = page.locator("#exportPath").inner_text().strip()
            check("导出路径已回显", bool(exp_path), exp_path)
            check("xlsx 文件存在", os.path.exists(exp_path), exp_path)
            if os.path.exists(exp_path):
                with zipfile.ZipFile(exp_path) as z:
                    names = z.namelist()
                    sheet = z.read("xl/worksheets/sheet1.xml").decode("utf-8")
                check("xlsx 含工作簿结构", "xl/workbook.xml" in names and "xl/styles.xml" in names, names)
                check("表头冻结", 'state="frozen"' in sheet)
                check("含自动筛选", "<autoFilter" in sheet)
                check("行数匹配", sheet.count("<row ") == 18, sheet.count("<row "))
                check("写入真实结果", "通过" in sheet or "失败" in sheet)
            page.screenshot(path=OUT + "/app_export.png", full_page=True)

            # ---------- 重置 + 暂停/停止 ----------
            page.click("#btnReset")
            page.wait_for_timeout(800)
            check("重置后全部待运行", page.locator(".badge.idle").count() == 17,
                  page.locator(".badge.idle").count())
            check("重置后通过归零", page.locator("#sPass").inner_text() == "0")

            page.click("#btnPlay")
            page.wait_for_timeout(500)
            page.click("#btnPause")
            page.wait_for_timeout(700)
            check("暂停后状态文案", "已暂停" in page.locator("#statusText").inner_text(),
                  page.locator("#statusText").inner_text())
            check("暂停按钮高亮", "paused" in (page.locator("#btnPause").get_attribute("class") or ""))
            page.click("#btnStop")
            page.wait_for_timeout(1200)
            check("停止后状态文案", "已停止" in page.locator("#statusText").inner_text(),
                  page.locator("#statusText").inner_text())
            page.click("#btnReset")
            page.wait_for_timeout(600)

            # ---------- 连接配置 ----------
            page.click("#btnCfg")
            page.wait_for_timeout(400)
            check("配置对话框打开", page.locator("#mask.show").count() == 1)
            check("地址已回填", page.locator("#fBase").input_value().startswith("http"),
                  page.locator("#fBase").input_value())
            check("密码框为空且掩码", page.locator("#fPwd").input_value() == "" and
                  page.locator("#fPwd").get_attribute("type") == "password")
            page.click("#btnTest")
            page.wait_for_timeout(9000)
            tm = page.locator("#testMsg").inner_text()
            check("测试连接有结果", ("连接成功" in tm) or ("✗" in tm), tm)
            page.screenshot(path=OUT + "/app_config.png", full_page=True)
            page.keyboard.press("Escape")
            page.wait_for_timeout(300)
            check("Esc 关闭对话框", page.locator("#mask.show").count() == 0)

            # ---------- 重载规则 ----------
            page.click("#btnReload")
            page.wait_for_timeout(900)
            check("重载后仍 17 条", page.locator("#tbody tr").count() == 17,
                  page.locator("#tbody tr").count())

            # ---------- 四类钩子 ----------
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
              "failed": [c["name"] + " :: " + c["detail"] for c in checks if not c["ok"]]}
    print(json.dumps(result, ensure_ascii=False, indent=2))
    os.makedirs(OUT, exist_ok=True)
    with open(OUT + "/app_verify.json", "w", encoding="utf-8") as f:
        json.dump({"checks": checks, "summary": result}, f, ensure_ascii=False, indent=2)
    sys.exit(0 if passed == len(checks) else 1)


if __name__ == "__main__":
    main()
