//go:build windows

package main

// 策略与设备的平台匹配校验。
//
// 后台策略带 platformType 字段，设备带 os 字段；两者不一致时下发会造成
// 「给安卓设备推 iOS/鸿蒙策略」这类乌龙。这里的映射与后台前端
// deviceUtil.js 的 DEVICE_TYPE 保持一致。
import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"unitest/internal/mdm"
)

// 后台 DEVICE_TYPE 取值。
const (
	platUnknown   = 0
	platAndroid   = 1
	platIOS       = 2
	platWindows   = 5
	platMacOS     = 7
	platHarmonyOS = 9
)

// platformOfOS 把设备 os 字段映射为后台平台类型。
func platformOfOS(osName string) int {
	switch strings.ToLower(strings.TrimSpace(osName)) {
	case "android":
		return platAndroid
	case "ios":
		return platIOS
	case "windows":
		return platWindows
	case "macos", "mac":
		return platMacOS
	case "harmonyos", "harmony", "ohos":
		return platHarmonyOS
	}
	return platUnknown
}

func platformName(p int) string {
	switch p {
	case platAndroid:
		return "Android"
	case platIOS:
		return "iOS"
	case platWindows:
		return "Windows"
	case platMacOS:
		return "macOS"
	case platHarmonyOS:
		return "HarmonyOS"
	}
	return "未知(" + strconv.Itoa(p) + ")"
}

// guardPolicyPlatform 是下发前的最后一道校验：策略平台必须与设备平台一致。
func guardPolicyPlatform(devOS string, policyPlatform int, policyName string) error {
	dev := platformOfOS(devOS)
	if dev == platUnknown {
		return fmt.Errorf("无法识别设备系统 %q，已拒绝下发「%s」", devOS, policyName)
	}
	if policyPlatform != dev {
		return fmt.Errorf("平台不匹配：设备是 %s，策略「%s」是 %s，已拒绝下发",
			platformName(dev), policyName, platformName(policyPlatform))
	}
	return nil
}

type policyDTO struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	PolicyType   int    `json:"policyType"`
	PlatformType int    `json:"platformType"`
	PlatformName string `json:"platformName"`
	Applicable   bool   `json:"applicable"`
}

// handlePolicyList 列出策略，并按目标设备平台标注是否可用。
// 默认只返回与该设备平台一致的策略，onlyCompatible=0 时返回全部（便于人工核对）。
func (a *App) handlePolicyList(w http.ResponseWriter, r *http.Request) {
	serial := strings.TrimSpace(r.URL.Query().Get("serial"))
	deviceID := strings.TrimSpace(r.URL.Query().Get("deviceId"))
	onlyCompatible := r.URL.Query().Get("onlyCompatible") != "0"

	base, tenant, user, pwd, has := a.store.view()
	if user == "" || !has {
		writeErr(w, 400, "未配置管理台账号")
		return
	}

	// 定位设备拿系统类型：优先用序列号（前端拿到的是 ADB 序列号）
	var devOS string
	var devName string
	if serial != "" {
		if rec, id, err := a.findBackendDevice(r.Context(), serial); err == nil && rec != nil {
			devOS = strings.TrimSpace(fmt.Sprintf("%v", rec["os"]))
			devName = strings.TrimSpace(fmt.Sprintf("%v", rec["deviceName"]))
			deviceID = strconv.FormatInt(id, 10)
		}
	} else if deviceID != "" {
		idNum, _ := strconv.ParseInt(deviceID, 10, 64)
		if rec, _, err := a.findBackendDeviceByID(r.Context(), idNum); err == nil && rec != nil {
			devOS = strings.TrimSpace(fmt.Sprintf("%v", rec["os"]))
			devName = strings.TrimSpace(fmt.Sprintf("%v", rec["deviceName"]))
		}
	}

	c := mdm.New(mdmConfigOf(base, tenant, user, pwd))
	doc, _, err := c.RawDo("GET", "/mdm/policies", url.Values{
		"limit": {"500"}, "offset": {"0"},
	}, nil)
	if err != nil {
		writeErr(w, 500, "查询策略失败："+err.Error())
		return
	}
	obj, _ := doc.(map[string]any)
	rows, _ := obj["rows"].([]any)

	devPlat := platformOfOS(devOS)
	list := make([]policyDTO, 0, len(rows))
	compatible := 0
	for _, item := range rows {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		pt := toInt(row["platformType"])
		dto := policyDTO{
			ID:           strings.TrimSpace(fmt.Sprintf("%v", row["id"])),
			Name:         strings.TrimSpace(fmt.Sprintf("%v", row["payloadDisplayName"])),
			PolicyType:   toInt(row["policytype"]),
			PlatformType: pt,
			PlatformName: platformName(pt),
			Applicable:   devPlat != platUnknown && pt == devPlat,
		}
		if dto.Applicable {
			compatible++
		}
		if onlyCompatible && deviceID != "" && !dto.Applicable {
			continue
		}
		list = append(list, dto)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Applicable != list[j].Applicable {
			return list[i].Applicable
		}
		return list[i].Name < list[j].Name
	})

	writeJSON(w, 200, map[string]any{
		"ok":             true,
		"deviceId":       deviceID,
		"deviceName":     devName,
		"deviceOS":       devOS,
		"devicePlatform": devPlat,
		"devicePlatName": platformName(devPlat),
		"policies":       list,
		"compatible":     compatible,
		"total":          len(rows),
	})
}

// handlePolicyDistribute 下发策略到设备，下发前强制校验平台匹配。
// 后台服务端本身不校验平台（实测把 iOS 策略下发到安卓设备也返回 200），
// 所以这一层校验是防止「安卓设备吃 iOS 策略」的唯一闸门。
func (a *App) handlePolicyDistribute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "只支持 POST")
		return
	}
	var req struct {
		Serial    string   `json:"serial"`
		DeviceID  string   `json:"deviceId"`
		PolicyIDs []string `json:"policyIds"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, 400, "请求格式错误："+err.Error())
		return
	}
	if (strings.TrimSpace(req.Serial) == "" && strings.TrimSpace(req.DeviceID) == "") || len(req.PolicyIDs) == 0 {
		writeErr(w, 400, "缺少 serial/deviceId 或 policyIds")
		return
	}

	// 前端传的是 ADB 序列号，这里统一换算成后台 deviceId
	var rec map[string]any
	var devID int64
	var err error
	if strings.TrimSpace(req.Serial) != "" {
		rec, devID, err = a.findBackendDevice(r.Context(), strings.TrimSpace(req.Serial))
	} else {
		devID, _ = strconv.ParseInt(strings.TrimSpace(req.DeviceID), 10, 64)
		rec, _, err = a.findBackendDeviceByID(r.Context(), devID)
	}
	if err != nil || rec == nil || devID == 0 {
		msg := "设备未在后台注册，无法下发策略"
		if err != nil {
			msg += "：" + err.Error()
		}
		writeErr(w, 400, msg)
		return
	}
	devOS := strings.TrimSpace(fmt.Sprintf("%v", rec["os"]))
	devName := strings.TrimSpace(fmt.Sprintf("%v", rec["deviceName"]))
	deviceIDStr := strconv.FormatInt(devID, 10)

	base, tenant, user, pwd, has := a.store.view()
	if user == "" || !has {
		writeErr(w, 400, "未配置管理台账号")
		return
	}
	c := mdm.New(mdmConfigOf(base, tenant, user, pwd))

	// 拉一次策略全集，建立 id -> 平台/名称 的索引
	doc, _, err := c.RawDo("GET", "/mdm/policies", url.Values{"limit": {"500"}, "offset": {"0"}}, nil)
	if err != nil {
		writeErr(w, 500, "查询策略失败："+err.Error())
		return
	}
	obj, _ := doc.(map[string]any)
	rowsAll, _ := obj["rows"].([]any)
	index := map[string]policyDTO{}
	for _, item := range rowsAll {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id := strings.TrimSpace(fmt.Sprintf("%v", row["id"]))
		pt := toInt(row["platformType"])
		index[id] = policyDTO{
			ID: id, Name: strings.TrimSpace(fmt.Sprintf("%v", row["payloadDisplayName"])),
			PlatformType: pt, PlatformName: platformName(pt),
		}
	}

	type item struct {
		PolicyID string `json:"policyId"`
		Name     string `json:"name"`
		OK       bool   `json:"ok"`
		Message  string `json:"message"`
	}
	results := make([]item, 0, len(req.PolicyIDs))
	accepted := make([]string, 0, len(req.PolicyIDs))

	for _, pid := range req.PolicyIDs {
		p, ok := index[pid]
		if !ok {
			results = append(results, item{PolicyID: pid, OK: false, Message: "策略不存在"})
			continue
		}
		// 关键闸门：平台必须一致
		if err := guardPolicyPlatform(devOS, p.PlatformType, p.Name); err != nil {
			results = append(results, item{PolicyID: pid, Name: p.Name, OK: false, Message: err.Error()})
			continue
		}
		results = append(results, item{PolicyID: pid, Name: p.Name, OK: true, Message: "平台匹配"})
		accepted = append(accepted, pid)
	}

	// 只下发通过校验的，逐条调用
	for i := range results {
		if !results[i].OK {
			continue
		}
		_, _, derr := c.RawDo("POST", "/mdm/policies/"+results[i].PolicyID+"/distribution", nil,
			map[string]any{"deviceIds": deviceIDStr})
		if derr != nil {
			results[i].OK = false
			results[i].Message = "下发失败：" + derr.Error()
			continue
		}
		results[i].Message = "已下发"
		a.appendLog("SYS", fmt.Sprintf("下发策略「%s」→ 设备 %s(%s，%s)",
			results[i].Name, devName, devOS, deviceIDStr))
	}

	okCount := 0
	for _, r0 := range results {
		if r0.OK {
			okCount++
		}
	}
	writeJSON(w, 200, map[string]any{
		"ok":         okCount == len(results),
		"deviceId":   deviceIDStr,
		"deviceName": devName,
		"deviceOS":   devOS,
		"results":    results,
		"accepted":   len(accepted),
		"rejected":   len(results) - okCount,
	})
}

// findBackendDeviceByID 按 deviceId 从设备列表取记录（列表接口字段最全）。
func (a *App) findBackendDeviceByID(parent context.Context, id int64) (map[string]any, string, error) {
	base, tenant, user, pwd, has := a.store.view()
	if user == "" || !has {
		return nil, "", fmt.Errorf("未配置管理台账号")
	}
	c := mdm.New(mdmConfigOf(base, tenant, user, pwd))
	doc, _, err := c.RawDo("GET", "/mdm/devices", url.Values{
		"limit": {"500"}, "offset": {"0"},
	}, nil)
	if err != nil {
		return nil, "", err
	}
	obj, _ := doc.(map[string]any)
	rows, _ := obj["rows"].([]any)
	for _, item := range rows {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if toInt(row["deviceId"]) == int(id) {
			return row, strings.TrimSpace(fmt.Sprintf("%v", row["os"])), nil
		}
	}
	return nil, "", fmt.Errorf("未找到 deviceId=%d 的设备", id)
}
