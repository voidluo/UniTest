//go:build windows

package main

// 设备就绪检查：把「连接 → 装包 → DO 提权 → 后台注册 → 绑定用户」串成一条可判定的检查链。
// 目的是在跑管控/擦除之前，先明确设备处在哪一步，避免带着半成品状态去做破坏性操作。
import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"unitest/internal/adbx"
	"unitest/internal/mdm"
)

// mdmPackage CY-UEM Android 客户端包名，DO 提权与指令下发都以它为准。
const mdmPackage = "com.cy.mdm"

type precheckItem struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Hint   string `json:"hint,omitempty"`
}

type precheckResult struct {
	OK       bool           `json:"ok"`
	Serial   string         `json:"serial"`
	Device   *adbx.Device   `json:"device,omitempty"`
	Backend  map[string]any `json:"backend,omitempty"`
	DeviceID int64          `json:"deviceId,omitempty"`
	Items    []precheckItem `json:"items"`
	Blocked  string         `json:"blocked,omitempty"` // 第一个未通过项的 key
}

func (a *App) handlePrecheck(w http.ResponseWriter, r *http.Request) {
	serial := strings.TrimSpace(r.URL.Query().Get("serial"))
	if serial == "" {
		serial = a.pickDevice("")
	}
	if serial == "" {
		writeJSON(w, 200, precheckResult{
			OK: false, Blocked: "connected",
			Items: []precheckItem{{
				Key: "connected", Name: "设备连接", OK: false,
				Detail: "没有检测到已连接的设备",
				Hint:   "用 USB 连接手机，开启「开发者选项 → USB 调试」，并在手机上允许本机调试",
			}},
		})
		return
	}

	res := a.runPrecheck(r.Context(), serial)
	writeJSON(w, 200, res)
}

func (a *App) runPrecheck(parent context.Context, serial string) precheckResult {
	res := precheckResult{Serial: serial, Items: []precheckItem{}}

	rn, err := a.adbRunner()
	if err != nil {
		res.Items = append(res.Items, precheckItem{Key: "connected", Name: "设备连接", OK: false,
			Detail: err.Error(), Hint: "内置 adb 释放失败"})
		res.Blocked = "connected"
		return res
	}

	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()

	snap, err := rn.Snapshot(ctx, serial)
	if err != nil {
		res.Items = append(res.Items, precheckItem{Key: "connected", Name: "设备连接", OK: false,
			Detail: err.Error(), Hint: "设备可能已断开或未授权"})
		res.Blocked = "connected"
		return res
	}
	res.Device = &snap

	connected := snap.State == "device"
	detail := snap.State
	if connected {
		detail = fmt.Sprintf("%s · %s · %s · Android %s", snap.Serial, snap.Model, snap.Brand, snap.AndroidVersion)
	}
	res.Items = append(res.Items, precheckItem{Key: "connected", Name: "设备连接", OK: connected,
		Detail: detail, Hint: "状态不是 device，请在手机上确认 USB 调试授权"})

	var installed bool
	verDetail := "未安装"
	if connected {
		out, _ := rn.Shell(ctx, serial, "pm list packages "+mdmPackage)
		installed = strings.Contains(out, "package:"+mdmPackage)
		if installed {
			verDetail = mdmPackage
			vout, _ := rn.Shell(ctx, serial, "dumpsys package "+mdmPackage+" | grep versionName")
			if v := strings.TrimSpace(strings.TrimPrefix(firstNonEmptyLine(vout, "versionName="), "versionName=")); v != "" {
				verDetail = mdmPackage + " v" + v
			}
		}
	}
	res.Items = append(res.Items, precheckItem{Key: "installed", Name: "MDM 已安装", OK: installed,
		Detail: verDetail, Hint: "请先安装客户端 " + mdmPackage})

	var isDO bool
	doDetail := "未激活"
	for _, o := range snap.Owners {
		if o.Type == "DeviceOwner" && o.PackageName == mdmPackage {
			isDO = true
			doDetail = o.Component
			break
		}
	}
	if !isDO && len(snap.Owners) > 0 {
		doDetail = "DO 被其它应用占用：" + snap.Owners[0].PackageName
	}
	res.Items = append(res.Items, precheckItem{Key: "do", Name: "DO 已提权", OK: isDO,
		Detail: doDetail, Hint: "需要 dpm set-device-owner 激活，且设备上不能残留其它 DO"})

	res.Items = append(res.Items, precheckItem{Key: "single_user", Name: "无多用户干扰", OK: snap.UserCount <= 1,
		Detail: fmt.Sprintf("%d 个用户", snap.UserCount), Hint: "DO 要求设备仅有主用户，分身/多用户需先清理"})

	// 后台登记情况
	backend, deviceID, err := a.findBackendDevice(parent, serial)
	regOK := err == nil && deviceID > 0
	regDetail := "后台未找到该序列号的设备"
	if regOK {
		regDetail = fmt.Sprintf("deviceId=%d · %v", deviceID, backend["deviceName"])
	} else if err != nil {
		regDetail = "查询失败：" + err.Error()
	}
	res.Backend = backend
	res.DeviceID = deviceID
	res.Items = append(res.Items, precheckItem{Key: "registered", Name: "后台已注册", OK: regOK,
		Detail: regDetail, Hint: "设备需先完成注册上报，后台出现记录后才能下发指令"})

	boundOK := false
	boundDetail := "-"
	if regOK {
		u := strings.TrimSpace(fmt.Sprintf("%v", backend["userName"]))
		if u != "" && u != "<nil>" {
			boundOK = true
			boundDetail = u
		} else {
			boundDetail = "未绑定用户"
		}
	}
	res.Items = append(res.Items, precheckItem{Key: "bound", Name: "已绑定用户", OK: boundOK,
		Detail: boundDetail, Hint: "未绑定用户的设备无法接收管控策略"})

	// 后台状态校验：设备侧重刷 DO 后后台可能仍是「已擦除」，两边状态会对不上。
	statusOK := false
	statusDetail := "-"
	if regOK {
		st := toInt(backend["status"])
		statusDetail = devStatusText(st)
		statusOK = st == devStatusUnactivated || st == devStatusActivated || st == devStatusEnrolled
	}
	res.Items = append(res.Items, precheckItem{Key: "status_active", Name: "后台状态有效", OK: statusOK,
		Detail: statusDetail, Hint: "后台处于已擦除/待擦除/已淘汰状态，需在后台重新注册或激活后再测"})

	for _, it := range res.Items {
		if !it.OK {
			res.Blocked = it.Key
			break
		}
	}
	res.OK = res.Blocked == ""
	return res
}

// findBackendDevice 在后台设备列表里按序列号找设备，返回记录与 deviceId。
func (a *App) findBackendDevice(parent context.Context, serial string) (map[string]any, int64, error) {
	_ = parent // 后台查询走 HTTP 客户端自身超时
	base, tenant, user, pwd, has := a.store.view()
	if user == "" || !has {
		return nil, 0, fmt.Errorf("未配置管理台账号")
	}

	c := mdm.New(mdmConfigOf(base, tenant, user, pwd))
	doc, _, err := c.RawDo("GET", "/mdm/devices", url.Values{
		"limit": {"200"}, "offset": {"0"},
	}, nil)
	if err != nil {
		return nil, 0, err
	}
	obj, ok := doc.(map[string]any)
	if !ok {
		return nil, 0, fmt.Errorf("设备列表返回格式异常")
	}
	rows, _ := obj["rows"].([]any)
	for _, item := range rows {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		sn := strings.TrimSpace(fmt.Sprintf("%v", row["serialNum"]))
		if sn != serial {
			continue
		}
		id := int64(0)
		switch v := row["deviceId"].(type) {
		case float64:
			id = int64(v)
		case string:
			fmt.Sscanf(v, "%d", &id)
		}
		return row, id, nil
	}
	return nil, 0, nil
}

// 后台设备状态取值（对应前端 deviceUtil.js 的 DEVICE_STATUS）。
const (
	devStatusObsoleted     = 0
	devStatusUnactivated   = 1
	devStatusActivated     = 2
	devStatusLost          = 3
	devStatusWiped         = 4
	devStatusToBeWiped     = 5
	devStatusToBeObsoleted = 6
	devStatusEnrolled      = 9
	devStatusDeactivated   = 10
)

func devStatusText(s int) string {
	switch s {
	case devStatusObsoleted:
		return "已淘汰"
	case devStatusUnactivated:
		return "未激活"
	case devStatusActivated:
		return "已激活"
	case devStatusLost:
		return "已丢失"
	case devStatusWiped:
		return "已擦除"
	case devStatusToBeWiped:
		return "待擦除"
	case devStatusToBeObsoleted:
		return "待淘汰"
	case devStatusEnrolled:
		return "已注册"
	case devStatusDeactivated:
		return "已停用"
	}
	return fmt.Sprintf("未知状态(%d)", s)
}

func toInt(v any) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case string:
		n := 0
		fmt.Sscanf(t, "%d", &n)
		return n
	}
	return 0
}

func firstNonEmptyLine(s, prefix string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, prefix) {
			return line
		}
	}
	return ""
}
