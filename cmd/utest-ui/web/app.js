/* UniTest 前端：全部数据来自本地 /api，仅做展示与交互，不持有任何凭据。 */
(function () {
  "use strict";

  var S = {
    cases: [], domains: [], tpls: [], cfg: {}, logs: [],
    running: false, paused: false, done: 0, total: 0,
    phase: "idle", lastConn: null, lastExport: null,
    domain: "all", mode: "all", onlyFail: false, query: "",
    curTpl: "", dirty: false, booted: false,
    logCount: -1, caseSig: ""
  };

  var SW_KEYS = ["trace", "retry", "safe", "autoExport", "log", "onlyFail"];

  var $ = function (s) { return document.querySelector(s); };
  var $$ = function (s) { return Array.prototype.slice.call(document.querySelectorAll(s)); };

  function esc(s) {
    return String(s == null ? "" : s).replace(/[&<>"']/g, function (m) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[m];
    });
  }

  function api(path, body, method) {
    var opt = { headers: { "Content-Type": "application/json" } };
    if (body !== undefined) { opt.method = method || "POST"; opt.body = JSON.stringify(body); }
    return fetch(path, opt).then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (j) {
        if (!r.ok) { throw new Error(j.error || ("HTTP " + r.status)); }
        return j;
      });
    });
  }

  var toastTimer = null;
  function toast(msg) {
    var t = $("#toast");
    t.textContent = msg;
    t.className = "toast show";
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { t.className = "toast"; }, 2200);
  }

  /* ---------- 模板 / 配置读取 ---------- */
  function swState() {
    var o = {};
    SW_KEYS.forEach(function (k) {
      var b = $('input[data-sw="' + k + '"]');
      o[k] = !!(b && b.checked);
    });
    return o;
  }

  function curCfg() {
    return {
      mode: S.mode,
      domain: S.domain,
      filter: ($("#fFilter").value || "").trim(),
      par: parseInt($("#fPar").value, 10) || 4,
      timeout: parseInt($("#fTimeout").value, 10) || 15000,
      sw: swState()
    };
  }

  function applyCfg(t) {
    S.mode = t.mode || "all";
    S.domain = t.domain || "all";
    $("#fFilter").value = t.filter || "";
    $("#fPar").value = t.par || 4;
    $("#fTimeout").value = t.timeout || 15000;
    SW_KEYS.forEach(function (k) {
      var b = $('input[data-sw="' + k + '"]');
      if (b) { b.checked = !!(t.sw && t.sw[k]); }
    });
    S.onlyFail = !!(t.sw && t.sw.onlyFail);
    S.dirty = false;
    renderModes(); renderSide(); renderTable(); renderStats(); renderTplState();
  }

  function modeName(m) {
    return { all: "全量回归", p0: "P0 冒烟", selected: "仅选中域" }[m] || m;
  }
  function domainName(k) {
    for (var i = 0; i < S.domains.length; i++) {
      if (S.domains[i].key === k) { return S.domains[i].title; }
    }
    return k;
  }

  function markDirty() { S.dirty = true; renderTplState(); }

  function findTpl(name) {
    for (var i = 0; i < S.tpls.length; i++) {
      if (S.tpls[i].name === name) { return S.tpls[i]; }
    }
    return null;
  }

  function renderTplSel() {
    var sel = $("#tplSel");
    var html = '<option value="">常用测试模板 (' + S.tpls.length + ")</option>";
    S.tpls.forEach(function (t) {
      html += '<option value="' + esc(t.name) + '">' + esc(t.name) + (t.builtin ? " · 内置" : "") + "</option>";
    });
    sel.innerHTML = html;
    sel.value = S.curTpl && findTpl(S.curTpl) ? S.curTpl : "";
    renderTplState();
  }

  function renderTplState() {
    var t = findTpl(S.curTpl);
    var st = $("#tplState");
    if (!t) {
      st.textContent = "未选择模板";
      st.className = "tpl-state";
      $("#curTplName").textContent = "未选择模板";
      $("#curTplDesc").textContent = "在中间区域选择或保存一套模板，可一键复用执行模式、测试域与自动化策略。";
      return;
    }
    st.textContent = (t.builtin ? "内置模板" : "自定义模板") + (S.dirty ? " · 已修改" : " · 已应用");
    st.className = "tpl-state" + (S.dirty ? " dirty" : "");
    $("#curTplName").textContent = t.name;
    $("#curTplDesc").textContent = t.desc || describeTpl(t);
  }

  function describeTpl(t) {
    var on = SW_KEYS.filter(function (k) { return t.sw && t.sw[k]; }).length;
    return modeName(t.mode) + " · " + domainName(t.domain) + " · 并发 " + t.par +
      " · " + on + " 项策略开启";
  }

  /* ---------- 用例筛选 ---------- */
  function targetCases() {
    var f = ($("#fFilter").value || "").trim().toLowerCase();
    return S.cases.filter(function (c) {
      if (S.mode === "p0" && c.level !== "P0") { return false; }
      if (S.domain !== "all" && c.domain !== S.domain) { return false; }
      if (S.mode === "selected" && S.domain === "all") { return false; }
      if (f && c.id.toLowerCase().indexOf(f) < 0 && c.name.toLowerCase().indexOf(f) < 0) { return false; }
      return true;
    });
  }

  function visible() {
    return targetCases().filter(function (c) {
      if (S.onlyFail && c.status !== "fail") { return false; }
      if (S.query) {
        var q = S.query.toLowerCase();
        if (c.id.toLowerCase().indexOf(q) < 0 && c.name.toLowerCase().indexOf(q) < 0) { return false; }
      }
      return true;
    });
  }

  /* ---------- 渲染 ---------- */
  function renderSide() {
    var html = S.domains.map(function (d) {
      var act = S.domain === d.key ? " active" : "";
      return '<button class="side-item' + act + '" data-key="' + esc(d.key) + '">' +
        esc(d.title) + '<span class="n">' + d.count + "</span></button>";
    }).join("");
    $("#sideList").innerHTML = html;
    $$("#sideList [data-key]").forEach(function (b) {
      b.addEventListener("click", function () {
        S.domain = b.getAttribute("data-key");
        markDirty(); renderSide(); renderTable(); renderStats();
      });
    });
    $("#sideCount").textContent = S.cases.length + " 条";
  }

  function renderModes() {
    $$("#modes .mode").forEach(function (b) {
      b.className = "mode" + (b.getAttribute("data-mode") === S.mode ? " on" : "");
    });
  }

  function badge(c) {
    if (S.running && c.status === "running") { return '<span class="badge running"><i></i>运行中</span>'; }
    if (c.status === "pass") { return '<span class="badge pass"><i></i>通过</span>'; }
    if (c.status === "fail") { return '<span class="badge fail"><i></i>失败</span>'; }
    if (c.status === "skip") { return '<span class="badge skip"><i></i>跳过</span>'; }
    return '<span class="badge idle"><i></i>待运行</span>';
  }

  function renderTable() {
    var rows = visible();
    $("#tbody").innerHTML = rows.map(function (c) {
      var cls = c.status === "fail" ? ' class="fail"' : "";
      var ms = c.ms > 0 ? '<span class="ms">' + c.ms + "ms</span>" : "";
      var msg = c.msg ? '<span class="msg">' + esc(c.msg) + "</span>" : "";
      return "<tr" + cls + "><td class='mono'>" + esc(c.id) + "</td><td class='case-name'>" + esc(c.name) +
        "</td><td><span class='kind'>" + esc(c.kind || "API") + "</span></td><td><span class='lvl " +
        esc(String(c.level).toLowerCase()) + "'>" + esc(c.level) + "</span></td><td>" + badge(c) +
        "</td><td style='text-align:right'>" + ms + "</td><td>" + msg + "</td></tr>";
    }).join("");
    $("#countHint").textContent = rows.length + " 条 / 共 " + S.cases.length + " 条";
    $("#chipFail").className = "chip" + (S.onlyFail ? " on" : "");
  }

  function renderStats() {
    var list = targetCases();
    var pass = 0, fail = 0, skip = 0, ms = 0, n = 0;
    list.forEach(function (c) {
      if (c.status === "idle" || c.status === "running") { return; }
      n++;
      if (c.status === "pass") { pass++; } else if (c.status === "skip") { skip++; } else { fail++; }
      ms += c.ms || 0;
    });
    $("#sTotal").textContent = list.length;
    $("#sPass").textContent = pass;
    $("#sFail").textContent = fail;
    $("#sSkip").textContent = skip;
    $("#sTime").textContent = ms > 0 ? (ms / 1000).toFixed(2) + "s" : "—";

    $("#tagPass").textContent = "通过 " + pass;
    $("#tagPass").className = "tag" + (pass > 0 ? " ok" : "");
    $("#tagFail").textContent = "失败 " + fail;
    $("#tagFail").className = "tag" + (fail > 0 ? " bad" : "");
    $("#tagSkip").textContent = "跳过 " + skip;

    var pct = list.length ? Math.round(n / list.length * 100) : 0;
    $("#bar").style.width = pct + "%";
    $("#bar").style.background = fail > 0 ? "var(--bad)" : (S.paused ? "var(--warn)" : "var(--ok)");
    $("#pct").textContent = pct + "%";
    $("#statusText").textContent = statusLine();
  }

  function statusLine() {
    if (S.phase === "running") { return "执行中 " + S.done + "/" + S.total + " …"; }
    if (S.phase === "paused") { return "已暂停（第 " + S.done + "/" + S.total + " 条后继续）"; }
    if (S.phase === "stopped") { return "已停止 · 保留已完成结果"; }
    if (S.phase === "idle") { return "就绪 · 共 " + targetCases().length + " 条待执行"; }
    var list = targetCases();
    var pass = 0, fail = 0, ms = 0;
    list.forEach(function (c) {
      if (c.status === "pass") { pass++; }
      if (c.status === "fail") { fail++; }
      if (c.status !== "idle") { ms += c.ms || 0; }
    });
    return "完成：共 " + list.length + " 条 · 通过 " + pass + " · 失败 " + fail + " · 耗时 " + ms + "ms";
  }

  function renderDiag() {
    var c = S.cfg || {};
    var host = (c.baseURL || "").replace(/^https?:\/\//, "");
    $("#envMini").textContent = (host || "未配置地址") + " · " + (c.tenant || "mdm") + " / " + (c.username || "—");
    $("#sidePath").textContent = $("#sidePath").textContent;
    $("#pathText").textContent = "规则目录 " + ($("#sidePath").textContent || "");

    var items = [];
    items.push({ ok: !!c.baseURL, t: "管理台地址", v: host ? "已配置" : "未配置" });
    items.push({ ok: !!c.hasPassword, t: "账号鉴权", v: c.hasPassword ? (c.username || "已保存") : "缺密码" });
    items.push({ ok: S.cases.length > 0, t: "规则文件解析", v: S.cases.length + " 条" });
    var lic = S.lastConn && S.lastConn.license ? S.lastConn.license : "未测试";
    items.push({ ok: !!(S.lastConn && S.lastConn.ok), t: "设备授权余量", v: lic });
    items.push({ ok: swState().safe, t: "破坏性操作白名单", v: swState().safe ? "已启用" : "已关闭" });

    $("#checkList").innerHTML = items.map(function (i) {
      return '<div class="check-item"><span class="ci ' + (i.ok ? "ok" : "warn") + '">' +
        (i.ok ? "✓" : "!") + "</span>" + esc(i.t) + '<span class="cv">' + esc(i.v) + "</span></div>";
    }).join("");

    $("#diagState").textContent = c.hasPassword && S.cases.length ? "已就绪" : "待配置";
  }

  function renderLogs() {
    if (S.logs.length === S.logCount) { return; }
    S.logCount = S.logs.length;
    var box = $("#logBody");
    box.innerHTML = S.logs.map(function (l) {
      return '<div class="l"><span class="ts">[' + esc(l.t) + ']</span> <span class="tag ' +
        esc(l.tag) + '">[' + esc(l.tag) + "]</span> " + esc(l.m) + "</div>";
    }).join("");
    box.scrollTop = box.scrollHeight;
  }

  function setButtons() {
    var p = S.phase;
    var run = p === "running" || p === "paused";
    $("#btnPlay").disabled = run;
    $("#btnPause").disabled = !run;
    $("#btnStop").disabled = !run;
    $("#btnPause").className = "icon-btn" + (p === "paused" ? " paused" : "");
    $("#btnRunMain").disabled = run;
    $("#runMainText").textContent = p === "running" ? "执行中…" : (p === "paused" ? "已暂停" : "一键运行测试");
    $("#envDot").className = "dot" + (S.cfg && S.cfg.hasPassword ? "" : " idle");
  }

  function renderAll() {
    renderSide(); renderModes(); renderTable(); renderStats(); renderDiag();
    renderTplSel(); renderLogs(); setButtons();
    if (!$("#fFilter").value) { $("#fFilter").value = ""; }
  }

  /* ---------- 刷新 ---------- */
  function refresh() {
    return api("/api/state").then(function (s) {
      S.cases = s.cases || [];
      S.domains = s.domains || [];
      S.tpls = s.templates || [];
      S.cfg = s.config || {};
      S.logs = s.logs || [];
      S.lastConn = s.lastConn || null;
      S.running = !!s.running;
      S.paused = !!s.paused;
      S.done = (s.progress && s.progress.done) || 0;
      S.total = (s.progress && s.progress.total) || 0;

      if (S.running) {
        S.phase = S.paused ? "paused" : "running";
      } else if (s.outcome === "stopped") {
        S.phase = "stopped";
      } else if (s.outcome === "done") {
        S.phase = "done";
      } else {
        S.phase = "idle";
      }
      if (s.rulesDir && $("#sidePath").textContent !== s.rulesDir) {
        $("#sidePath").textContent = s.rulesDir;
      }
      if (s.tplDir) { $("#pathText").textContent = "规则目录 " + (s.rulesDir || "") + " · 模板目录 " + s.tplDir; }

      // 表格签名变化才重绘，避免轮询时闪烁
      var sig = S.cases.map(function (c) { return c.id + c.status + c.ms; }).join("|") + "#" + S.domain + S.mode + S.onlyFail + S.query;
      if (sig !== S.caseSig) {
        S.caseSig = sig;
        renderSide(); renderTable(); renderStats();
      } else {
        renderStats();
      }
      renderDiag(); renderLogs(); renderTplSel(); setButtons();
      S.booted = true;
      return s;
    }).catch(function (e) {
      if (!S.booted) { toast("无法连接本地服务：" + e.message); }
    });
  }

  var timer = null;
  function schedule() {
    clearTimeout(timer);
    timer = setTimeout(function () {
      refresh().then(schedule);
    }, S.running ? 500 : 3000);
  }

  /* ---------- 运行控制 ---------- */
  function startRun() {
    if (S.running) { return; }
    var cfg = curCfg();
    api("/api/run", {
      mode: cfg.mode, domain: cfg.domain, filter: cfg.filter,
      par: cfg.par, timeout: cfg.timeout, sw: cfg.sw, tplName: S.curTpl || "",
      device: DEV.cur || ""
    }).then(function (r) {
      S.phase = "running";
      S.running = true;
      S.total = r.total || 0;
      setButtons();
      toast("已开始执行 " + (r.total || 0) + " 条用例");
      refresh();
    }).catch(function (e) { toast(e.message); });
  }

  function togglePause() {
    var want = !S.paused;
    api("/api/pause", { paused: want }).then(function () {
      S.paused = want;
      S.phase = want ? "paused" : "running";
      setButtons(); renderStats();
      toast(want ? "已暂停（当前用例跑完生效）" : "继续执行");
      refresh();
    }).catch(function (e) { toast(e.message); });
  }

  function stopRun() {
    api("/api/stop", {}).then(function () {
      toast("正在停止…");
      refresh();
    }).catch(function (e) { toast(e.message); });
  }

  function resetAll() {
    api("/api/reset", {}).then(function () {
      S.phase = "idle";
      toast("已重置");
      refresh();
    }).catch(function (e) { toast(e.message); });
  }

  /* ---------- 模板操作 ---------- */
  function openTplSave() {
    var cfg = curCfg();
    var on = SW_KEYS.filter(function (k) { return cfg.sw[k]; });
    $("#tplSummary").innerHTML =
      "将保存：执行模式 <b>" + esc(modeName(cfg.mode)) + "</b> · 测试域 <b>" + esc(domainName(cfg.domain)) + "</b><br>" +
      "规则过滤 <b>" + esc(cfg.filter || "无") + "</b> · 并发 <b>" + cfg.par + "</b> · 超时 <b>" + cfg.timeout + "ms</b><br>" +
      "自动化策略 <b>" + on.length + " 项开启</b>（" + (on.map(swLabel).join("、") || "无") + "）";
    var t = findTpl(S.curTpl);
    var custom = S.tpls.filter(function (x) { return !x.builtin; }).length;
    $("#tplName").value = t && !S.dirty && !t.builtin ? t.name + " 副本" : "我的模板 " + (custom + 1);
    $("#tplMask").classList.add("show");
    $("#tplName").focus();
    $("#tplName").select();
  }

  function swLabel(k) {
    return { trace: "留痕", retry: "重试", safe: "跳过破坏性", autoExport: "自动导出", log: "报文日志", onlyFail: "仅看失败" }[k] || k;
  }

  function confirmTplSave() {
    var name = ($("#tplName").value || "").trim();
    if (!name) { toast("请填写模板名称"); $("#tplName").focus(); return; }
    var cfg = curCfg();
    api("/api/templates", {
      name: name, mode: cfg.mode, domain: cfg.domain, filter: cfg.filter,
      par: cfg.par, timeout: cfg.timeout, sw: cfg.sw
    }).then(function (r) {
      S.tpls = r.templates || [];
      S.curTpl = name;
      S.dirty = false;
      $("#tplMask").classList.remove("show");
      renderTplSel(); renderDiag();
      toast("模板已保存：" + name);
      refresh();
    }).catch(function (e) { toast(e.message); });
  }

  function delTpl() {
    if (!S.curTpl) { toast("请先在下拉框选择一个模板"); return; }
    var t = findTpl(S.curTpl);
    if (t && t.builtin) { toast("内置模板不可删除，可修改后另存为新模板"); return; }
    api("/api/templates/delete", { name: S.curTpl }).then(function (r) {
      S.tpls = r.templates || [];
      S.curTpl = "";
      S.dirty = false;
      renderTplSel(); renderDiag();
      toast("已删除模板（当前配置保留）");
      refresh();
    }).catch(function (e) { toast(e.message); });
  }

  /* ---------- 导出 ---------- */
  function doExport() {
    var dom = S.domain || "";
    api("/api/export?domain=" + encodeURIComponent(dom), undefined, "GET").then(function (r) {
      S.lastExport = r;
      toast("已导出 " + r.count + " 条结果");
      var box = $("#exportCard");
      if (box) {
        box.style.display = "block";
        $("#exportName").textContent = String(r.path).split(/[\\/]/).pop();
        $("#exportPath").textContent = r.path;
      }
      refresh();
    }).catch(function (e) { toast(e.message); });
  }

  /* ---------- 连接配置 ---------- */
  function openCfg() {
    var c = S.cfg || {};
    $("#fBase").value = c.baseURL || "https://";
    $("#fTenant").value = c.tenant || "mdm";
    $("#fUser").value = c.username || "admin";
    $("#fPwd").value = "";
    $("#fPwd").type = "password";
    $("#fPwd").placeholder = c.hasPassword ? "留空表示不修改已保存的密码" : "请输入密码";
    $("#remember").checked = true;
    $("#testMsg").className = "test-msg";
    $("#testMsg").textContent = "";
    $("#mask").classList.add("show");
  }

  function saveCfg() {
    api("/api/config", {
      baseURL: $("#fBase").value,
      tenant: $("#fTenant").value,
      username: $("#fUser").value,
      password: $("#fPwd").value
    }).then(function (r) {
      S.cfg = r.config || {};
      $("#mask").classList.remove("show");
      renderDiag(); setButtons();
      toast("连接信息已保存到本机");
      refresh();
    }).catch(function (e) { toast(e.message); });
  }

  function testConn() {
    var msg = $("#testMsg");
    msg.className = "test-msg";
    msg.textContent = "正在验证连接…";
    api("/api/config/test", {
      baseURL: $("#fBase").value,
      tenant: $("#fTenant").value,
      username: $("#fUser").value,
      password: $("#fPwd").value
    }).then(function (r) {
      if (r.ok) {
        msg.className = "test-msg ok";
        msg.textContent = "✓ 连接成功（" + (r.platform || "管理台") + " · " + (r.latencyMs || 0) + "ms）" +
          (r.license ? " · " + r.license : "");
      } else {
        msg.className = "test-msg err";
        msg.textContent = "✗ " + (r.message || "连接失败");
      }
      refresh();
    }).catch(function (e) {
      msg.className = "test-msg err";
      msg.textContent = "✗ " + e.message;
    });
  }

  /* ---------- 事件绑定 ---------- */
  function bind() {
    $("#btnPlay").addEventListener("click", startRun);
    $("#btnRunMain").addEventListener("click", startRun);
    $("#btnPause").addEventListener("click", togglePause);
    $("#btnStop").addEventListener("click", stopRun);
    $("#btnReset").addEventListener("click", resetAll);
    $("#btnExport").addEventListener("click", doExport);
    $("#btnCfg").addEventListener("click", openCfg);
    $("#btnReload").addEventListener("click", function () {
      api("/api/reload", {}).then(function (r) {
        S.curTpl = "";
        toast("规则已重新加载：" + r.cases + " 条");
        refresh();
      }).catch(function (e) { toast(e.message); });
    });

    $("#q").addEventListener("input", function () {
      S.query = this.value.trim();
      renderTable();
    });
    $("#chipFail").addEventListener("click", function () {
      S.onlyFail = !S.onlyFail;
      var b = $('input[data-sw="onlyFail"]');
      if (b) { b.checked = S.onlyFail; }
      renderTable(); markDirty();
    });

    $$("#modes .mode").forEach(function (b) {
      b.addEventListener("click", function () {
        S.mode = b.getAttribute("data-mode");
        renderModes(); renderTable(); renderStats(); markDirty();
      });
    });
    $$('#swGrid input[type="checkbox"]').forEach(function (box) {
      box.addEventListener("change", function () {
        if (box.getAttribute("data-sw") === "onlyFail") {
          S.onlyFail = box.checked;
          renderTable();
        }
        markDirty(); renderDiag();
      });
    });
    ["#fFilter", "#fPar", "#fTimeout"].forEach(function (s) {
      $(s).addEventListener("input", function () { markDirty(); renderTable(); renderStats(); });
    });

    $("#sideAll").addEventListener("click", function () {
      S.domain = "all"; S.mode = "all";
      renderSide(); renderModes(); renderTable(); renderStats(); markDirty();
    });
    $("#sideNone").addEventListener("click", function () {
      S.mode = "selected"; S.domain = "all";
      renderSide(); renderModes(); renderTable(); renderStats(); markDirty();
    });

    $("#tplSel").addEventListener("change", function () {
      var name = this.value;
      S.curTpl = name;
      var t = findTpl(name);
      if (!t) { S.dirty = false; renderTplState(); return; }
      applyCfg(t);
      toast("已套用模板：" + t.name);
      refresh();
    });
    $("#btnTplSave").addEventListener("click", openTplSave);
    $("#tplConfirm").addEventListener("click", confirmTplSave);
    ["#tplCancel", "#tplClose"].forEach(function (s) {
      $(s).addEventListener("click", function () { $("#tplMask").classList.remove("show"); });
    });
    $("#tplMask").addEventListener("click", function (e) {
      if (e.target === this) { this.classList.remove("show"); }
    });
    $("#tplName").addEventListener("keydown", function (e) {
      if (e.key === "Enter") { confirmTplSave(); }
    });
    $("#btnTplDel").addEventListener("click", delTpl);

    ["#dlgClose", "#dlgCancel"].forEach(function (s) {
      $(s).addEventListener("click", function () { $("#mask").classList.remove("show"); });
    });
    $("#mask").addEventListener("click", function (e) {
      if (e.target === this) { this.classList.remove("show"); }
    });
    document.addEventListener("keydown", function (e) {
      if (e.key === "Escape") {
        $("#tplMask").classList.remove("show");
        $("#mask").classList.remove("show");
        $("#devMask").classList.remove("show");
      }
    });
    $("#dlgSave").addEventListener("click", saveCfg);
    $("#btnTest").addEventListener("click", testConn);
    $("#eye").addEventListener("click", function () {
      var p = $("#fPwd");
      var show = p.type === "password";
      p.type = show ? "text" : "password";
      this.style.color = show ? "var(--muted)" : "";
    });

    $("#btnPick").addEventListener("click", function () {
      toast("规则文件位于 " + ($("#sidePath").textContent || "rules/") + "，可直接编辑后点「重载规则」");
    });
    $("#btnClearRules").addEventListener("click", function () {
      $("#fFilter").value = "";
      markDirty(); renderTable(); renderStats();
      toast("已清除过滤条件");
    });
    $("#btnCopyLog").addEventListener("click", function () {
      var text = S.logs.map(function (l) { return "[" + l.t + "] [" + l.tag + "] " + l.m; }).join("\n");
      navigator.clipboard.writeText(text).then(function () { toast("已复制 " + S.logs.length + " 行日志"); })
        .catch(function () { toast("复制失败，可手动选择日志文本"); });
    });
    $("#btnClearLog").addEventListener("click", function () { toast("日志由执行引擎写入，重置后继续累积"); });
    var reveal = $("#btnReveal");
    if (reveal) {
      reveal.addEventListener("click", function () {
        var p = S.lastExport ? S.lastExport.path : $("#sidePath").textContent;
        api("/api/reveal", { path: p || "" }).catch(function (e) { toast(e.message); });
      });
    }

    // 设备与调试
    $("#btnDevices").addEventListener("click", openDevices);
    ["#devClose", "#devClose2"].forEach(function (s) {
      $(s).addEventListener("click", closeDevices);
    });
    $("#btnScanDev").addEventListener("click", scanDevices);
    $("#btnPrecheck").addEventListener("click", runPrecheck);
    $("#btnWipe").addEventListener("click", wipeEnterprise);
    $("#btnRestartAdb").addEventListener("click", restartAdb);
    $("#btnRunCmd").addEventListener("click", runDevCmd);
    $("#btnShot").addEventListener("click", devShot);
    $("#policyToggle").addEventListener("click", togglePolicy);
    $("#btnPolicyLoad").addEventListener("click", function (e) {
      e.stopPropagation();
      loadPolicies();
    });
    $("#policyAll").addEventListener("change", togglePolicyAll);
    $("#btnPolicyPush").addEventListener("click", pushPolicies);
    $$("#devMask .q").forEach(function (b) {
      b.addEventListener("click", function () {
        $("#devCmd").value = b.getAttribute("data-cmd");
        runDevCmd();
      });
    });
    $("#devCmd").addEventListener("keydown", function (e) {
      if (e.key === "Enter") { runDevCmd(); }
    });
  }

  /* ---------- 设备与调试 ---------- */
  var DEV = { list: [], cur: "", adb: null };

  function openDevices() {
    $("#devMask").classList.add("show");
    loadAdbStatus();
    scanDevices();
  }

  function closeDevices() {
    $("#devMask").classList.remove("show");
  }

  function loadAdbStatus() {
    api("/api/adb/status").then(function (r) {
      DEV.adb = r;
      $("#adbInfo").textContent = r.available
        ? "adb " + (r.version || "") + " · " + r.path
        : "adb 不可用：" + (r.error || "未知原因");
    }).catch(function (e) {
      $("#adbInfo").textContent = "adb 检测失败：" + e.message;
    });
  }

  function renderDevTarget() {
    $("#devTarget").textContent = DEV.cur ? "当前设备 " + DEV.cur : "未选择设备";
  }

  function scanDevices() {
    var box = $("#devList");
    box.innerHTML = '<div class="dev-empty">正在扫描设备…</div>';
    api("/api/devices").then(function (r) {
      DEV.list = r.devices || [];
      if (!r.ok) {
        box.innerHTML = '<div class="dev-empty">' + esc(r.error || "扫描失败") + "</div>";
        return;
      }
      if (!DEV.list.length) {
        box.innerHTML = '<div class="dev-empty">未检测到设备<br>' +
          "用 USB 连接手机，开启「开发者选项 → USB 调试」，并在手机上允许本机调试</div>";
        DEV.cur = "";
        renderDevTarget();
        return;
      }
      box.innerHTML = DEV.list.map(function (d) {
        var own = (d.owners || [])[0];
        var ownHtml = own
          ? '<span class="own">' + esc(own.type === "DeviceOwner" ? "DO" : "PO") + " · " + esc(own.packageName) + "</span>"
          : '<span class="own none">未激活</span>';
        var st = d.state === "device" ? "" : '<span class="st">' + esc(d.state) + "</span>";
        var os = [d.brand, d.rom, d.androidVersion ? "Android " + d.androidVersion : ""].filter(Boolean).join(" · ");
        return '<div class="dev-item' + (d.serial === DEV.cur ? " on" : "") + '" data-sn="' + esc(d.serial) + '">' +
          '<span class="sn">' + esc(d.serial) + "</span>" +
          '<span><span class="md">' + esc(d.model || "-") + '</span><br><span class="os">' + esc(os) + "</span></span>" +
          st + ownHtml + "</div>";
      }).join("");

      $$("#devList .dev-item").forEach(function (item) {
        item.addEventListener("click", function () {
          DEV.cur = item.getAttribute("data-sn");
          $$("#devList .dev-item").forEach(function (x) { x.classList.remove("on"); });
          item.classList.add("on");
          renderDevTarget();
          $("#devOut").textContent = "已选择 " + DEV.cur + "，可执行命令或截图";
          $("#devShotWrap").style.display = "none";
          runPrecheck();
          if ($("#policyBody").className.indexOf("show") >= 0) {
            POL.loaded = false;
            loadPolicies();
          }
        });
      });

      if (!DEV.cur || !DEV.list.some(function (d) { return d.serial === DEV.cur; })) {
        var online = DEV.list.filter(function (d) { return d.state === "device"; })[0];
        DEV.cur = (online || DEV.list[0]).serial;
        var hit = $$("#devList .dev-item").filter(function (x) {
          return x.getAttribute("data-sn") === DEV.cur;
        })[0];
        if (hit) { hit.classList.add("on"); }
      }
      renderDevTarget();
      runPrecheck();
    }).catch(function (e) {
      box.innerHTML = '<div class="dev-empty">扫描失败：' + esc(e.message) + "</div>";
    });
  }

  function runDevCmd() {
    var cmd = ($("#devCmd").value || "").trim();
    if (!cmd) { return; }
    if (!DEV.cur) { toast("请先选择设备"); return; }
    var out = $("#devOut");
    out.textContent = "执行中…";
    api("/api/device/shell", { serial: DEV.cur, cmd: cmd }).then(function (r) {
      var head = (r.ok ? "✓ " : "✗ ") + cmd + "   (" + (r.durationMs || 0) + "ms)\n" + new Array(46).join("─") + "\n";
      out.textContent = head + (r.output || r.error || "（无输出）");
    }).catch(function (e) {
      out.textContent = "执行失败：" + e.message;
    });
  }

  function devShot() {
    if (!DEV.cur) { toast("请先选择设备"); return; }
    var img = $("#devShot");
    img.src = "/api/device/screenshot?serial=" + encodeURIComponent(DEV.cur) + "&t=" + Date.now();
    $("#devShotWrap").style.display = "block";
    $("#devOut").textContent = "已请求截图，正在拉取…";
    img.onload = function () { $("#devOut").textContent = "截图已更新（" + img.naturalWidth + "×" + img.naturalHeight + "）"; };
    img.onerror = function () { $("#devOut").textContent = "截图失败，请确认设备已授权调试"; };
  }

  function restartAdb() {
    $("#devMsg").textContent = "正在重启 adb 服务…";
    api("/api/adb/restart", {}).then(function (r) {
      $("#devMsg").textContent = r.ok ? "adb 服务已重启" : ("重启失败：" + (r.error || ""));
      loadAdbStatus();
      setTimeout(scanDevices, 800);
    }).catch(function (e) { $("#devMsg").textContent = "重启失败：" + e.message; });
  }

  function runPrecheck() {
    if (!DEV.cur) {
      $("#devCheckList").innerHTML = '<div class="pci"><span class="pcd">选择设备后自动检查</span></div>';
      $("#btnWipe").disabled = true;
      return;
    }
    $("#devCheckList").innerHTML = '<div class="pci"><span class="pcd">检查中…</span></div>';
    api("/api/device/precheck?serial=" + encodeURIComponent(DEV.cur)).then(function (r) {
      DEV.pre = r;
      var html = (r.items || []).map(function (it) {
        return '<div class="pci" title="' + esc(it.detail) + '">' +
          '<span class="pcdot ' + (it.ok ? "ok" : "no") + '"></span>' +
          '<span class="pcn">' + esc(it.name) + "</span>" +
          '<span class="pcd">' + esc(it.detail) + "</span></div>";
      }).join("");
      $("#devCheckList").innerHTML = html || '<div class="pci"><span class="pcd">无检查项</span></div>';
      $("#btnWipe").disabled = !r.ok;
      if (!r.ok && r.blocked) {
        var miss = (r.items || []).filter(function (x) { return !x.ok; })[0];
        $("#devMsg").textContent = "就绪检查未通过：" + (miss ? miss.name + " — " + miss.detail : r.blocked);
      } else if (r.ok) {
        $("#devMsg").textContent = "就绪检查全部通过，可下发管控与擦除指令";
      }
    }).catch(function (e) {
      $("#devCheckList").innerHTML = '<div class="pci"><span class="pcd">检查失败：' + esc(e.message) + "</span></div>";
      $("#btnWipe").disabled = true;
    });
  }

  function wipeEnterprise() {
    var pre = DEV.pre;
    if (!pre || !pre.ok) { toast("请先通过设备就绪检查"); return; }
    if (!window.confirm("即将擦除设备 " + DEV.cur + " 上的企业数据。\n\n· 仅擦除企业数据，个人数据保留\n· 不会恢复出厂设置\n· 该操作不可逆\n\n继续？")) {
      return;
    }
    var t = window.prompt("请输入设备序列号以确认：", "");
    if (t === null) { return; }
    if (t.trim() !== DEV.cur) { toast("确认文本不匹配，已取消"); return; }

    $("#devMsg").textContent = "正在下发擦除企业数据指令…";
    $("#btnWipe").disabled = true;
    api("/api/device/wipe-enterprise", { serial: DEV.cur, confirmText: t.trim() }).then(function (r) {
      $("#devMsg").textContent = r.message || "已下发擦除企业数据指令";
      toast("已下发：仅擦除企业数据");
      $("#devOut").textContent = "擦除指令已下发\n" + new Array(46).join("─") +
        "\n设备: " + r.serial + "\ndeviceId: " + r.deviceId +
        "\n擦除类型: 仅企业数据（eraseDataType=" + r.eraseType + "）\n个人数据保留，不会恢复出厂";
      setTimeout(runPrecheck, 1500);
    }).catch(function (e) {
      $("#devMsg").textContent = "下发失败：" + e.message;
      toast(e.message);
      $("#btnWipe").disabled = false;
    });
  }

  /* ---------- 管控策略 ---------- */
  var POL = { list: [], device: "", loaded: false };

  var POLICY_TYPE = {
    1: "配置", 2: "限制", 3: "系统合规", 4: "应用合规", 5: "丢失合规",
    6: "时间围栏", 7: "地理围栏", 9: "微信QQ", 10: "短信", 11: "围栏",
    12: "输入法", 14: "执勤", 15: "门禁", 16: "白名单", 17: "黑名单",
    44: "围栏", 45: "围栏"
  };

  function typeName(t) { return POLICY_TYPE[t] || ("类型" + t); }

  function togglePolicy() {
    var body = $("#policyBody");
    var show = body.className.indexOf("show") < 0;
    body.className = "dev-block-body" + (show ? " show" : "");
    if (show && (!POL.loaded || POL.device !== DEV.cur)) { loadPolicies(); }
  }

  function loadPolicies() {
    if (!DEV.cur) {
      $("#policyList").innerHTML = '<div class="pitem"><span class="pn">请先选择设备</span></div>';
      $("#policyBadge").textContent = "未选择设备";
      return;
    }
    $("#policyList").innerHTML = '<div class="pitem"><span class="pn">正在从平台读取策略…</span></div>';
    api("/api/policy/list?serial=" + encodeURIComponent(DEV.cur) + "&onlyCompatible=0")
      .then(function (r) {
        POL.list = r.policies || [];
        POL.device = DEV.cur;
        POL.loaded = true;
        renderPolicies(r);
      })
      .catch(function (e) {
        $("#policyList").innerHTML = '<div class="pitem"><span class="pn">读取失败：' + esc(e.message) + "</span></div>";
      });
  }

  function renderPolicies(r) {
    var usable = POL.list.filter(function (x) { return x.applicable; }).length;
    $("#policyBadge").textContent = "可用 " + usable + " / 共 " + POL.list.length;
    $("#policyHint").textContent = r.deviceOS
      ? "设备平台 " + (r.devicePlatName || r.deviceOS) + "，不匹配的已禁用"
      : "";

    $("#policyList").innerHTML = POL.list.map(function (p) {
      var cls = "pitem" + (p.applicable ? "" : " dis");
      var dis = p.applicable ? "" : " disabled";
      return '<label class="' + cls + '" title="' + esc(p.name + " · " + p.platformName) + '">' +
        '<input type="checkbox" value="' + esc(p.id) + '"' + dis + ">" +
        '<span class="pn">' + esc(p.name) + "</span>" +
        '<span class="pt">' + esc(typeName(p.policyType)) + "</span>" +
        '<span class="pp' + (p.applicable ? "" : " bad") + '">' + esc(p.platformName) + "</span></label>";
    }).join("");

    $$("#policyList input[type=checkbox]").forEach(function (c) {
      c.addEventListener("change", updatePushBtn);
    });
    $("#policyAll").checked = false;
    updatePushBtn();
  }

  function updatePushBtn() {
    var n = $$("#policyList input[type=checkbox]:checked").length;
    var btn = $("#btnPolicyPush");
    btn.disabled = n === 0;
    btn.textContent = n ? "下发选中 (" + n + ")" : "下发选中";
  }

  function togglePolicyAll() {
    var on = $("#policyAll").checked;
    $$("#policyList input[type=checkbox]").forEach(function (c) {
      if (!c.disabled) { c.checked = on; }
    });
    updatePushBtn();
  }

  function pushPolicies() {
    var ids = $$("#policyList input[type=checkbox]:checked").map(function (c) { return c.value; });
    if (!ids.length) { return; }
    var dev = DEV.cur;
    if (!window.confirm("将 " + ids.length + " 条策略下发到设备 " + dev + "？\n\n平台不匹配的策略已在列表里禁用，不会提交。")) {
      return;
    }
    $("#policyHint").textContent = "下发中…";
    api("/api/policy/distribute", { serial: dev, policyIds: ids }).then(function (r) {
      var okN = 0;
      (r.results || []).forEach(function (x) { if (x.ok) { okN++; } });
      var msg = "下发完成：" + okN + " 条成功" + (r.rejected ? "，" + r.rejected + " 条被拒" : "");
      $("#policyHint").textContent = msg;
      $("#devMsg").textContent = msg;
      toast(msg);
      var bad = (r.results || []).filter(function (x) { return !x.ok; });
      if (bad.length) {
        $("#devOut").textContent = "部分策略被拒绝：\n" + bad.map(function (x) {
          return "· " + x.name + " → " + x.message;
        }).join("\n");
      }
      setTimeout(loadPolicies, 2500);
      if (typeof refresh === "function") { refresh(); }
    }).catch(function (e) {
      $("#policyHint").textContent = "下发失败：" + e.message;
      toast(e.message);
    });
  }

  /* ---------- 启动 ---------- */
  bind();
  refresh().then(function () { schedule(); });
})();
