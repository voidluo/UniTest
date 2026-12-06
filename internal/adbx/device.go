//go:build windows

package adbx

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Owner 表示设备上已激活的设备管理员（DO / PO）。
type Owner struct {
	Type        string `json:"type"` // DeviceOwner | ProfileOwner
	UserID      int    `json:"userId"`
	PackageName string `json:"packageName"`
	Component   string `json:"component"`
}

// Device 是一台已连接设备的状态快照。
type Device struct {
	Serial         string  `json:"serial"`
	State          string  `json:"state"` // device / unauthorized / offline
	Model          string  `json:"model"`
	Brand          string  `json:"brand"`
	AndroidVersion string  `json:"androidVersion"`
	SDK            int     `json:"sdk"`
	Rom            string  `json:"rom"`
	Owners         []Owner `json:"owners"`
	UserCount      int     `json:"userCount"`
	AccountCount   int     `json:"accountCount"`
}

// Devices 列出当前连接设备，并对在线设备并发采集属性。
func (r *Runner) Devices(ctx context.Context) ([]Device, error) {
	cctx, cancel := withTimeout(ctx, 10*time.Second)
	defer cancel()

	out, err := r.Exec(cctx, "devices", "-l")
	if err != nil {
		return nil, err
	}

	list := parseDeviceList(out)
	var wg sync.WaitGroup
	for i := range list {
		if list[i].State != "device" {
			continue
		}
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r.enrich(ctx, &list[idx])
		}(i)
	}
	wg.Wait()
	return list, nil
}

func parseDeviceList(out string) []Device {
	var list []Device
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		d := Device{Serial: fields[0], State: fields[1], Owners: []Owner{}}
		for _, f := range fields[2:] {
			if strings.HasPrefix(f, "model:") {
				d.Model = strings.TrimPrefix(f, "model:")
			}
		}
		list = append(list, d)
	}
	return list
}

func (r *Runner) enrich(parent context.Context, d *Device) {
	ctx, cancel := withTimeout(parent, 6*time.Second)
	defer cancel()

	// 一次 getprop 取全部属性，避免多次往返
	if props, err := r.Shell(ctx, d.Serial, "getprop"); err == nil {
		p := parseGetProp(props)
		if v := firstNonEmpty(p["ro.product.brand"], p["ro.product.manufacturer"]); v != "" {
			d.Brand = v
		}
		if v := firstNonEmpty(p["ro.product.marketname"], p["ro.product.model"]); v != "" {
			d.Model = v
		}
		d.AndroidVersion = p["ro.build.version.release"]
		if sdk, err := strconv.Atoi(strings.TrimSpace(p["ro.build.version.sdk"])); err == nil {
			d.SDK = sdk
		}
		d.Rom = detectRom(p)
	}

	d.Owners = r.queryOwners(ctx, d.Serial)

	if out, err := r.Shell(ctx, d.Serial, "pm list users"); err == nil {
		n := 0
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, "UserInfo{") {
				n++
			}
		}
		d.UserCount = n
	}

	if out, err := r.Shell(ctx, d.Serial, "dumpsys account"); err == nil {
		n := 0
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(strings.TrimSpace(l), "Account {name=") {
				n++
			}
		}
		d.AccountCount = n
	}
}

var propLine = regexp.MustCompile(`^\[([^\]]+)\]:\s*\[([^\]]*)\]$`)

func parseGetProp(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if g := propLine.FindStringSubmatch(strings.TrimSpace(line)); len(g) == 3 {
			m[g[1]] = g[2]
		}
	}
	return m
}

// detectRom 通过系统属性识别定制 ROM，用于跨品牌测试时的差异判断。
func detectRom(p map[string]string) string {
	switch {
	case p["ro.mi.os.version.name"] != "":
		return "HyperOS " + p["ro.mi.os.version.name"]
	case p["ro.miui.ui.version.name"] != "":
		return "MIUI " + p["ro.miui.ui.version.name"]
	case p["ro.build.version.opporom"] != "":
		return "ColorOS " + p["ro.build.version.opporom"]
	case p["ro.vivo.os.version"] != "":
		return "OriginOS " + p["ro.vivo.os.version"]
	case p["ro.build.version.emui"] != "":
		return "EMUI " + p["ro.build.version.emui"]
	case p["hw_sc.build.platform.version"] != "":
		return "HarmonyOS " + p["hw_sc.build.platform.version"]
	case p["ro.build.version.oneui"] != "":
		return "OneUI " + p["ro.build.version.oneui"]
	case strings.Contains(p["ro.build.display.id"], "HarmonyOS"):
		return "HarmonyOS"
	}
	if v := p["ro.build.version.release"]; v != "" {
		return "Android " + v
	}
	return ""
}

var ownerLine = regexp.MustCompile(`(?i)User\s+(\d+):\s*admin=([^,\s]+)[^\n]*?(DeviceOwner|ProfileOwner)`)

// queryOwners 先读 dpm list-owners，旧系统再用 dumpsys device_policy 兜底。
func (r *Runner) queryOwners(ctx context.Context, serial string) []Owner {
	var owners []Owner
	if out, err := r.Shell(ctx, serial, "dpm list-owners"); err == nil && !strings.Contains(out, "Unknown command") {
		for _, g := range ownerLine.FindAllStringSubmatch(out, -1) {
			uid, _ := strconv.Atoi(g[1])
			comp := g[2]
			pkg := comp
			if i := strings.IndexByte(comp, '/'); i > 0 {
				pkg = comp[:i]
			}
			owners = append(owners, Owner{Type: g[3], UserID: uid, PackageName: pkg, Component: comp})
		}
		if len(owners) > 0 {
			return owners
		}
	}

	out, err := r.Shell(ctx, serial, "dumpsys device_policy")
	if err != nil {
		return owners
	}
	// 兜底：从 device_policy 里捞 admin 组件与 owner 标记
	seen := map[string]bool{}
	curType := ""
	for _, line := range strings.Split(out, "\n") {
		l := strings.TrimSpace(line)
		switch {
		case strings.Contains(l, "Device Owner"):
			curType = "DeviceOwner"
		case strings.Contains(l, "Profile Owner"):
			curType = "ProfileOwner"
		}
		if idx := strings.Index(l, "admin="); idx >= 0 && curType != "" {
			comp := strings.Trim(l[idx+len("admin="):], " ,}")
			if comp == "" || seen[comp] {
				continue
			}
			seen[comp] = true
			pkg := comp
			if i := strings.IndexByte(comp, '/'); i > 0 {
				pkg = comp[:i]
			}
			owners = append(owners, Owner{Type: curType, PackageName: pkg, Component: comp})
		}
	}
	return owners
}

// Snapshot 采集单台设备的状态快照（供设备面板展示）。
func (r *Runner) Snapshot(ctx context.Context, serial string) (Device, error) {
	cctx, cancel := withTimeout(ctx, 10*time.Second)
	defer cancel()

	out, err := r.Exec(cctx, "devices", "-l")
	if err != nil {
		return Device{}, err
	}
	for _, d := range parseDeviceList(out) {
		if d.Serial != serial {
			continue
		}
		if d.State == "device" {
			r.enrich(ctx, &d)
		}
		return d, nil
	}
	return Device{}, fmt.Errorf("设备 %s 未连接", serial)
}

// Screenshot 抓取设备截图 PNG 字节。
func (r *Runner) Screenshot(ctx context.Context, serial string) ([]byte, error) {
	cctx, cancel := withTimeout(ctx, 20*time.Second)
	defer cancel()

	args := []string{}
	if serial != "" {
		args = append(args, "-s", serial)
	}
	args = append(args, "exec-out", "screencap", "-p")
	return r.ExecBytes(cctx, args...)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
