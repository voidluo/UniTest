//go:build windows

package main

// 擦除企业数据（不可逆）。
//
// 安全约束（三重）：
//  1. 擦除类型在服务端硬编码为 ENTERPRISE_ONLY("26")，接口不接受任何类型参数，
//     从根本上排除误用 "25"（擦除全部数据 = 恢复出厂）。
//  2. 前端必须回传与设备序列号完全一致的确认文本，否则拒绝。
//  3. 下发前重新跑一次就绪检查，未注册 / 未 DO 提权一律不下发。
import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"unitest/internal/mdm"
)

// 后台 WIPE_DATA 取值：25=全部数据 26=仅企业数据 27=保留用户数据 28=擦除用户数据。
// 本工具只允许 26；其余值一律不下发。
const wipeEnterpriseOnly = "26"

var errWipeRefused = errors.New("擦除条件不满足")

func (a *App) handleWipeEnterprise(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "只支持 POST")
		return
	}
	var req struct {
		Serial      string `json:"serial"`
		ConfirmText string `json:"confirmText"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, 400, "请求格式错误："+err.Error())
		return
	}
	req.Serial = strings.TrimSpace(req.Serial)
	if req.Serial == "" {
		writeErr(w, 400, "缺少设备序列号")
		return
	}
	if strings.TrimSpace(req.ConfirmText) != req.Serial {
		writeErr(w, 400, "确认文本与设备序列号不一致，已取消")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	pre := a.runPrecheck(ctx, req.Serial)
	if pre.DeviceID == 0 {
		writeErr(w, 400, "设备未在后台注册，无法下发擦除指令（先完成注册与激活）")
		return
	}
	if !allOK(pre.Items, "do") || !allOK(pre.Items, "connected") {
		writeErr(w, 400, "设备未满足擦除前置条件：连接正常且已完成 DO 提权")
		return
	}

	base, tenant, user, pwd, has := a.store.view()
	if user == "" || !has {
		writeErr(w, 400, "未配置管理台账号")
		return
	}

	body := map[string]any{
		"deviceIds":     strconv.FormatInt(pre.DeviceID, 10),
		"eraseDataType": wipeEnterpriseOnly,
	}
	c := mdm.New(mdmConfigOf(base, tenant, user, pwd))
	if _, status, err := c.RawDo("PUT", "/mdm/devices/commands/eraseData", nil, body); err != nil {
		a.appendLog("SYS", fmt.Sprintf("擦除企业数据失败 device=%d: %v", pre.DeviceID, err))
		writeErr(w, 500, "下发擦除指令失败："+err.Error())
		return
	} else {
		_ = status
	}

	a.appendLog("SYS", fmt.Sprintf("已下发「仅擦除企业数据」deviceId=%d sn=%s（eraseDataType=%s）",
		pre.DeviceID, req.Serial, wipeEnterpriseOnly))
	writeJSON(w, 200, map[string]any{
		"ok":        true,
		"deviceId":  pre.DeviceID,
		"serial":    req.Serial,
		"wipeType":  "enterprise-only",
		"eraseType": wipeEnterpriseOnly,
		"message":   "已下发「仅擦除企业数据」，设备将清除企业数据并保留个人数据",
	})
}

func allOK(items []precheckItem, key string) bool {
	for _, it := range items {
		if it.Key == key {
			return it.OK
		}
	}
	return false
}

// guardWipeType 是给测试用的断言：除 26 之外的取值都必须被拒绝。
func guardWipeType(v string) error {
	if strings.TrimSpace(v) != wipeEnterpriseOnly {
		return fmt.Errorf("%w：只允许擦除企业数据（%s），收到 %q", errWipeRefused, wipeEnterpriseOnly, v)
	}
	return nil
}
