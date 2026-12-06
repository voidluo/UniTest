//go:build windows

package main

// 用例执行：串行执行（避免对管理台造成突发压力），逐条回写结果与日志。
import (
	"errors"
	"fmt"
	"strings"
	"time"

	"unitest/internal/mdm"
	"unitest/internal/rules"
)

func mdmConfigOf(base, tenant, user, pwd string) mdm.Config {
	return mdm.Config{BaseURL: base, Tenant: tenant, Username: user, Password: pwd}
}

func (a *App) execCases(seq int, targets []rules.Case, cfg mdm.Config, req runReq, stop <-chan struct{}) {
	startAll := time.Now()
	client := mdm.New(cfg)
	if req.Timeout > 0 {
		client.SetTimeout(time.Duration(req.Timeout) * time.Millisecond)
	}
	runner := &rules.Runner{
		Client:          client,
		SkipDestructive: req.Sw["safe"],
		ADB:             a.adbLazy(),
		DeviceSerial:    a.pickDevice(req.Device),
	}

	pass, fail, skip := 0, 0, 0
	stopped := false

	for i, c := range targets {
		select {
		case <-stop:
			stopped = true
		default:
		}
		if stopped {
			break
		}

		// 暂停只在用例之间生效：当前用例会跑完，避免断开已发出的请求。
		if !a.waitIfPaused(stop) {
			stopped = true
			break
		}

		a.appendLog("RUN", fmt.Sprintf("%s %s 开始", c.ID, c.Name))
		begin := time.Now()
		err := runner.Run(c)
		if err != nil && req.Sw["retry"] && !errors.Is(err, rules.ErrSkip) {
			a.appendLog("RUN", fmt.Sprintf("%s 首次失败，重试一次：%s", c.ID, clip(err.Error(), 80)))
			err = runner.Run(c)
		}
		dur := time.Since(begin).Milliseconds()

		status, msg := "pass", ""
		switch {
		case err == nil:
			pass++
		case errors.Is(err, rules.ErrSkip):
			status, msg = "skip", strings.TrimPrefix(err.Error(), "skip: ")
			skip++
		default:
			status, msg = "fail", err.Error()
			fail++
		}

		a.mu.Lock()
		if r, ok := a.results[c.ID]; ok {
			r.Status, r.Ms, r.Msg = status, dur, msg
		}
		a.done = i + 1
		a.mu.Unlock()

		switch {
		case err == nil:
			if req.Sw["log"] {
				a.appendLog("PASS", fmt.Sprintf("%s 通过 · %dms", c.ID, dur))
			}
		case errors.Is(err, rules.ErrSkip):
			a.appendLog("SYS", fmt.Sprintf("%s 跳过 · %s", c.ID, clip(msg, 120)))
		default:
			a.appendLog("FAIL", fmt.Sprintf("%s 失败 · %dms · %s", c.ID, dur, clip(msg, 140)))
		}
	}

	total := time.Since(startAll).Milliseconds()

	a.mu.Lock()
	a.running = false
	a.stopCh = nil
	a.paused = false
	if stopped {
		a.lastOutcome = "stopped"
	} else {
		a.lastOutcome = "done"
	}
	done := a.done
	a.mu.Unlock()

	tag := "SYS"
	if stopped {
		tag = "SYS"
	}
	a.appendLog(tag, fmt.Sprintf("执行结束 · 完成 %d/%d · 通过 %d · 失败 %d · 跳过 %d · 耗时 %dms",
		done, len(targets), pass, fail, skip, total))

	if req.Sw["autoExport"] && !stopped && fail == 0 {
		if p, n, err := a.exportXLSX(req.Domain); err == nil {
			a.appendLog("SYS", fmt.Sprintf("自动导出 %d 条结果 → %s", n, p))
		} else {
			a.appendLog("SYS", "自动导出失败："+err.Error())
		}
	}
}

// waitIfPaused 在暂停状态下等待；返回 false 表示期间收到了停止信号。
func (a *App) waitIfPaused(stop <-chan struct{}) bool {
	for {
		a.mu.Lock()
		p := a.paused
		a.mu.Unlock()
		if !p {
			return true
		}
		select {
		case <-stop:
			return false
		case <-time.After(120 * time.Millisecond):
		}
	}
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func (a *App) setLastConn(c *connResult) {
	a.mu.Lock()
	cp := *c
	a.lastConn = &cp
	a.mu.Unlock()
}

func (a *App) lastConnSnapshot() *connResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lastConn == nil {
		return nil
	}
	cp := *a.lastConn
	return &cp
}
