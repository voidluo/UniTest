#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""从效果图生成内嵌界面：保留 HTML/CSS，替换为真实脚本并补必要容器。"""
import io
import re

SRC = "D:/program/UniTest/design/mockup.html"
DST = "D:/program/UniTest/cmd/utest-ui/web/index.html"

with io.open(SRC, encoding="utf-8") as f:
    html = f.read()

head = html.split("<script>")[0]

# 标题
head = head.replace("<title>UniTest · 界面效果图 v2</title>", "<title>UniTest · MDM 自动化测试</title>")

# 诊断列表容器加 id，供接口数据渲染
head = head.replace('<div class="check-list">', '<div class="check-list" id="checkList">')

# 密码框不再预置任何值
head = head.replace(
    '<input class="inp" id="fPwd" type="password" value="demo-password">',
    '<input class="inp" id="fPwd" type="password" value="" placeholder="留空表示不修改已保存的密码">')

# 右栏加入「最近导出」卡片
export_card = '''        <div class="tpl-card" id="exportCard" style="display:none">
          <div class="k">最近导出</div>
          <div class="v" id="exportName">—</div>
          <div class="d" id="exportPath" style="word-break:break-all"></div>
          <button class="mini" id="btnReveal" style="margin-top:7px">打开所在文件夹</button>
        </div>
'''
head = head.replace('      </aside>\n    </div>\n\n    <!-- 用例清单 -->',
                    export_card + '      </aside>\n    </div>\n\n    <!-- 用例清单 -->')

# 并发参数当前未真正并发，明确标注避免误导
head = head.replace("<label>并发数</label>", '<label title="当前版本串行执行，该值保留供后续启用">并发（串行）</label>')

# 底部说明改成真实提示
head = re.sub(r'<div class="hint">.*?</div>',
              '<div class="hint">UniTest v0.4 · 数据来自本地执行引擎 · 规则与模板均为外部文件，修改后无需重新编译 exe</div>',
              head, flags=re.S)

# 真实窗口：去掉「模拟窗口」外观（假标题栏 + 灰底 + 圆角阴影卡片），界面铺满整个窗口
override = '''<style>
html, body { height: 100%; }
body { padding: 0; background: var(--surface); display: block; overflow: hidden; }
.stage { max-width: none; height: 100%; margin: 0; }
.win { height: 100%; border: 0; border-radius: 0; box-shadow: none; display: flex; flex-direction: column; }
.titlebar { display: none !important; }
.hint { display: none !important; }
.main3 { flex: 0 0 auto; }
.pane.center { overflow: visible; }
.table-wrap { flex: 1 1 auto; overflow: auto; min-height: 0; }
.log-body { flex: 0 0 76px; }
/* 窗口内压缩纵向间距，把高度让给用例表 */
.panel-body { padding: 10px 11px; }
.drop { padding: 8px 10px; }
.field-row { margin-top: 10px; }
.group-title { margin: 12px 0 8px; }
.mode { padding: 8px 9px; }
.sw-row { padding: 4px 0; }
.panel-foot { margin-top: 11px; padding-top: 10px; }
</style>
</head>'''
head = head.replace("</head>", override)

# 顶部工具条加「设备」入口
head = head.replace(
    '      <button class="tbtn" id="btnReload"',
    '      <button class="tbtn" id="btnDevices" title="连接设备进行实时调试">\n'
    '        <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3">'
    '<rect x="5" y="1.6" width="6" height="12.8" rx="1.6"/><path d="M7.2 12.6h1.6" stroke-linecap="round"/></svg>\n'
    '        设备\n'
    '      </button>\n'
    '      <button class="tbtn" id="btnReload"')

# 设备与调试对话框
dev_dialog = '''<!-- 设备与调试 -->
<div class="mask" id="devMask">
  <div class="dlg wide" role="dialog" aria-modal="true" aria-label="设备与调试">
    <div class="dlg-head">
      <div><h3>设备与调试</h3><div class="sub" id="adbInfo">正在检测 adb…</div></div>
      <button class="dlg-close" id="devClose" title="关闭"><svg width="11" height="11" viewBox="0 0 10 10"><path d="M2 2l6 6M8 2l-6 6" stroke="currentColor" stroke-width="1.3"/></svg></button>
    </div>
    <div class="dlg-body" style="padding-bottom:0">
      <div class="dev-bar">
        <button class="mini" id="btnScanDev">重新扫描</button>
        <button class="mini" id="btnRestartAdb">重启 adb 服务</button>
        <span class="dev-hint">USB 连接手机并开启「USB 调试」，首次需在手机上允许本机调试</span>
      </div>
      <div class="dev-list" id="devList"></div>

      <div class="dev-check">
        <div class="dev-check-head"><span>设备就绪检查</span><button class="mini" id="btnPrecheck">重新检查</button></div>
        <div class="dev-check-list" id="devCheckList"><div class="pci"><span class="pcd">选择设备后自动检查</span></div></div>
      </div>

      <div class="dev-cmd">
        <div class="dev-cmd-head"><span>命令台</span><span class="dev-target" id="devTarget">未选择设备</span></div>
        <div class="dev-quick">
          <button class="mini q" data-cmd="getprop ro.product.model">型号</button>
          <button class="mini q" data-cmd="getprop ro.build.version.release">系统版本</button>
          <button class="mini q" data-cmd="dpm list-owners">DO/PO 状态</button>
          <button class="mini q" data-cmd="pm list packages -3">第三方应用</button>
          <button class="mini q" data-cmd="dumpsys device_policy">策略详情</button>
          <button class="mini q" data-cmd="logcat -d -t 100">最近日志</button>
        </div>
        <div class="dev-input-row">
          <input class="inp" id="devCmd" placeholder="adb shell 命令，例如 getprop ro.product.brand" spellcheck="false">
          <button class="btn primary" id="btnRunCmd">执行</button>
          <button class="btn" id="btnShot">截图</button>
        </div>
        <pre class="dev-out" id="devOut">（输出将显示在这里）</pre>
        <div class="dev-shot-wrap" id="devShotWrap"><img id="devShot" alt="设备截图"></div>

        <div class="dev-block">
          <div class="dev-block-head" id="policyToggle">
            <span>管控策略</span>
            <span class="dev-badge" id="policyBadge">点击展开</span>
          </div>
          <div class="dev-block-body" id="policyBody">
            <div class="policy-bar">
              <button class="mini" id="btnPolicyLoad">刷新</button>
              <label class="pchk"><input type="checkbox" id="policyAll"> 全选可用</label>
              <span class="policy-hint" id="policyHint"></span>
              <button class="btn primary sm" id="btnPolicyPush" disabled>下发选中</button>
            </div>
            <div class="policy-list" id="policyList"></div>
          </div>
        </div>

        <div class="dev-danger">
          <span class="dd-title">危险操作</span>
          <button class="btn danger" id="btnWipe" disabled>仅擦除企业数据</button>
          <span class="dd-note">擦除企业数据、保留个人数据，不会恢复出厂；就绪检查通过后才可执行</span>
        </div>
      </div>
    </div>
    <div class="dlg-foot">
      <span class="test-msg" id="devMsg">调试通道会真实作用在设备上，重启/擦除类命令已被拦截</span>
      <button class="btn" id="devClose2">关闭</button>
    </div>
  </div>
</div>

<!-- 存为模板 -->'''
head = head.replace('<!-- 存为模板 -->', dev_dialog, 1)

# 设备面板样式
dev_css = '''
/* 设备与调试面板 */
.dlg.wide { width: 880px; }
.dlg.wide .dlg-body { max-height: calc(100vh - 176px); overflow-y: auto; }
.dev-bar { display: flex; align-items: center; gap: 8px; margin-bottom: 10px; }
.dev-hint { font-size: 10.5px; color: var(--faint); margin-left: auto; }
.dev-list { max-height: 132px; overflow: auto; border: 1px solid var(--line); border-radius: 7px; background: var(--surface); }
.dev-empty { padding: 18px 12px; text-align: center; color: var(--faint); font-size: 11.5px; line-height: 1.8; }
.dev-item { display: flex; align-items: center; gap: 10px; padding: 8px 11px; border-bottom: 1px solid var(--line-soft); cursor: pointer; }
.dev-item:last-child { border-bottom: 0; }
.dev-item:hover { background: var(--surface-2); }
.dev-item.on { background: var(--blue-soft); }
.dev-item .sn { font-family: ui-monospace, Consolas, monospace; font-size: 11px; color: var(--muted); min-width: 132px; }
.dev-item .md { font-size: 11.5px; font-weight: 600; }
.dev-item .os { font-size: 10.5px; color: var(--faint); }
.dev-item .own { margin-left: auto; font-size: 10px; padding: 1px 6px; border-radius: 4px; background: var(--ok-bg); color: var(--ok); }
.dev-item .own.none { background: var(--surface-3); color: var(--faint); }
.dev-item .st { font-size: 10px; padding: 1px 6px; border-radius: 4px; background: var(--warn-bg); color: var(--warn); }
.dev-cmd { margin-top: 12px; }
.dev-cmd-head { display: flex; align-items: center; gap: 8px; font-size: 11.5px; font-weight: 600; }
.dev-target { margin-left: auto; font-size: 10.5px; color: var(--faint); font-weight: 400; }
.dev-quick { display: flex; flex-wrap: wrap; gap: 6px; margin: 7px 0; }
.dev-input-row { display: flex; gap: 8px; margin: 8px 0; }
.dev-input-row .inp { flex: 1 1 auto; width: auto; min-width: 0; }
.dev-input-row .btn { flex: 0 0 auto; white-space: nowrap; }
.dev-out {
  margin: 0; height: 158px; overflow: auto; padding: 9px 11px;
  background: var(--surface-2); border: 1px solid var(--line); border-radius: 7px;
  font: 11px/1.65 ui-monospace, Consolas, "Microsoft YaHei", monospace;
  color: var(--muted); white-space: pre-wrap; word-break: break-all;
}
.dev-shot-wrap { margin-top: 8px; display: none; text-align: center; }
.dev-shot-wrap img { max-width: 100%; max-height: 260px; border: 1px solid var(--line); border-radius: 7px; }
/* 就绪检查与危险操作 */
.dev-check { margin-top: 10px; border: 1px solid var(--line); border-radius: 7px; overflow: hidden; }
.dev-check-head { display: flex; align-items: center; justify-content: space-between; padding: 7px 11px; border-bottom: 1px solid var(--line-soft); font-size: 11.5px; font-weight: 600; background: var(--surface-2); }
.dev-check-list { max-height: 186px; overflow: auto; }
.pci { display: flex; align-items: center; gap: 8px; padding: 5px 11px; font-size: 11px; border-bottom: 1px solid var(--line-soft); }
.pci:last-child { border-bottom: 0; }
.pcdot { width: 7px; height: 7px; border-radius: 50%; flex: 0 0 auto; background: var(--faint); }
.pcdot.ok { background: var(--ok); }
.pcdot.no { background: var(--bad); }
.pcn { min-width: 84px; color: var(--text); flex: 0 0 auto; }
.pcd { color: var(--faint); font-size: 10.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dev-danger { margin-top: 12px; padding-top: 11px; border-top: 1px dashed var(--line); display: flex; align-items: center; gap: 10px; }
.dd-title { font-size: 11px; font-weight: 600; color: var(--bad); flex: 0 0 auto; }
.btn.danger { background: var(--bad); color: #fff; border-color: var(--bad); flex: 0 0 auto; }
.btn.danger:disabled { opacity: .4; }
.dd-note { font-size: 10.5px; color: var(--faint); }
/* 策略下发区块 */
.dev-block { margin-top: 12px; border: 1px solid var(--line); border-radius: 7px; overflow: hidden; }
.dev-block-head { display: flex; align-items: center; justify-content: space-between; padding: 7px 11px; background: var(--surface-2); cursor: pointer; font-size: 11.5px; font-weight: 600; }
.dev-block-head:hover { background: var(--surface-3); }
.dev-badge { font-size: 10px; color: var(--faint); font-weight: 400; }
.dev-block-body { display: none; padding: 9px 11px; }
.dev-block-body.show { display: block; }
.policy-bar { display: flex; align-items: center; gap: 8px; margin-bottom: 7px; }
.pchk { display: flex; align-items: center; gap: 4px; font-size: 11px; color: var(--muted); }
.policy-hint { margin-left: auto; font-size: 10.5px; color: var(--faint); }
.btn.sm { padding: 4px 10px; font-size: 11px; }
.policy-list { max-height: 170px; overflow: auto; border: 1px solid var(--line-soft); border-radius: 6px; }
.pitem { display: flex; align-items: center; gap: 8px; padding: 5px 9px; border-bottom: 1px solid var(--line-soft); font-size: 11px; cursor: pointer; }
.pitem:last-child { border-bottom: 0; }
.pitem:hover { background: var(--surface-2); }
.pitem.dis { opacity: .45; cursor: not-allowed; }
.pitem .pn { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pitem .pt { font-size: 10px; color: var(--faint); flex: 0 0 auto; }
.pitem .pp { font-size: 9.5px; padding: 1px 5px; border-radius: 4px; background: var(--surface-3); color: var(--faint); flex: 0 0 auto; }
.pitem .pp.bad { background: transparent; border: 1px solid var(--bad); color: var(--bad); }
'''
head = head.replace('</style>\n</head>', dev_css + '</style>\n</head>')

out = head + '<script src="/app.js"></script>\n</body>\n</html>\n'
with io.open(DST, "w", encoding="utf-8", newline="\n") as f:
    f.write(out)

print("written", DST, len(out), "bytes")
print("has checkList:", 'id="checkList"' in out)
print("has exportCard:", 'id="exportCard"' in out)
print("has app.js:", '/app.js' in out)
print("no demo pwd:", "demo-password" not in out)
