package rules

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"unitest/internal/adbx"
	"unitest/internal/mdm"
)

// ErrSkip 表示本轮按配置跳过该用例（如破坏性用例被开关屏蔽）。
var ErrSkip = errors.New("skip")

// Runner 按规则文件执行用例。
type Runner struct {
	Client *mdm.Client
	// SkipDestructive 为 true 时跳过标记了 destructive 的用例。
	SkipDestructive bool
	// ADB 设备通道；用例含 adb 步骤时使用。
	ADB *adbx.Runner
	// DeviceSerial 目标设备序列号，为空时设备类用例按跳过处理。
	DeviceSerial string
}

// uniqSeq 保证同进程内生成的唯一串不重复。
var uniqSeq uint64

// nextUniq 生成用例内可用的唯一串，供 ${__uniq} 使用。
func nextUniq() string {
	n := atomic.AddUint64(&uniqSeq, 1)
	return fmt.Sprintf("%d%03d", time.Now().UnixMilli()%100000000, n%1000)
}

// Run 执行单条用例；返回 error 即为失败原因。
func (r *Runner) Run(c Case) (retErr error) {
	if len(c.Steps) == 0 {
		return fmt.Errorf("用例 %s 未定义任何步骤", c.ID)
	}
	if c.Destructive && r.SkipDestructive {
		return fmt.Errorf("%w: 已开启「跳过破坏性用例」", ErrSkip)
	}
	// 设备类用例在无设备时按跳过处理，避免无设备的机器上一片红。
	if caseNeedsDevice(c) && (r.ADB == nil || strings.TrimSpace(r.DeviceSerial) == "") {
		return fmt.Errorf("%w: 当前没有已连接并授权的设备", ErrSkip)
	}
	// __uniq 每条用例独立生成，用于创建不重名的临时对象；
	// __testPassword 从环境变量读取，避免把测试账号密码写进规则文件。
	vars := map[string]string{
		"__uniq":         nextUniq(),
		"__testPassword": os.Getenv("UNITEST_TEST_PASSWORD"),
	}

	// 失败时执行回收步骤，避免中途断掉留下测试数据。
	defer func() {
		if retErr == nil || len(c.Cleanup) == 0 {
			return
		}
		for _, st := range c.Cleanup {
			if _, _, err := r.doStep(st, vars); err != nil {
				retErr = fmt.Errorf("%w；另外兜底清理失败：%v", retErr, err)
			}
		}
	}()

	for i, st := range c.Steps {
		stepName := st.Name
		if stepName == "" {
			stepName = "步骤 " + strconv.Itoa(i+1)
		}

		doc, status, err := r.doStep(st, vars)
		if err != nil {
			// 负向验证：期望的失败状态码命中时视为该步骤成功。
			if st.Request.ExpectStatus > 0 && status == st.Request.ExpectStatus {
				doc = map[string]any{}
			} else {
				return fmt.Errorf("[%s] %w", stepName, err)
			}
		}

		for name, path := range st.Save {
			if path == "status" {
				vars[name] = strconv.Itoa(status)
				continue
			}
			v, ok := lookup(doc, path)
			if !ok {
				return fmt.Errorf("[%s] 保存变量 %s 失败：响应中没有 %s", stepName, name, path)
			}
			vars[name] = toString(v)
		}

		for _, a := range st.Assert {
			if err := check(a, doc, status, vars); err != nil {
				if a.Msg != "" {
					return fmt.Errorf("[%s] %s（%v）", stepName, a.Msg, err)
				}
				return fmt.Errorf("[%s] %w", stepName, err)
			}
		}
	}
	return nil
}

// caseNeedsDevice 判断用例是否依赖真机。
func caseNeedsDevice(c Case) bool {
	for _, s := range c.Steps {
		if s.ADB != nil {
			return true
		}
	}
	for _, s := range c.Cleanup {
		if s.ADB != nil {
			return true
		}
	}
	return false
}

// doStep 按步骤类型分发到 HTTP 或设备通道。
func (r *Runner) doStep(st Step, vars map[string]string) (any, int, error) {
	if st.ADB != nil {
		return r.doADB(st.ADB, vars)
	}
	return r.do(st.Request, vars)
}

// doADB 执行一步设备 shell，把输出包装成 {output, command, exitCode, error} 供断言。
// 命令返回非 0 时不直接判失败——有些命令（如 grep 无匹配）输出仍有意义，交给断言决定。
func (r *Runner) doADB(a *ADBStep, vars map[string]string) (any, int, error) {
	if r.ADB == nil {
		return nil, 0, fmt.Errorf("%w: 本机未找到 adb", ErrSkip)
	}
	if strings.TrimSpace(r.DeviceSerial) == "" {
		return nil, 0, fmt.Errorf("%w: 未选择设备", ErrSkip)
	}
	cmd := strings.TrimSpace(subst(a.Shell, vars))
	if cmd == "" {
		return nil, 0, fmt.Errorf("adb 步骤缺少 shell 命令")
	}

	secs := a.Timeout
	if secs <= 0 {
		secs = 15
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(secs)*time.Second)
	defer cancel()

	out, err := r.ADB.Shell(ctx, r.DeviceSerial, cmd)
	doc := map[string]any{
		"output":   out,
		"command":  cmd,
		"exitCode": 0,
		"serial":   r.DeviceSerial,
	}
	if err != nil {
		doc["exitCode"] = 1
		doc["error"] = err.Error()
	}
	return doc, 0, nil
}

func (r *Runner) do(req Request, vars map[string]string) (any, int, error) {
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	path := subst(req.Path, vars)

	q := url.Values{}
	for k, v := range req.Query {
		q.Set(k, subst(v, vars))
	}

	var body any
	if req.Body != nil {
		body = substAny(req.Body, vars)
	}

	if req.Auth == "none" {
		status, err := r.Client.DoNoAuth(path)
		return nil, status, err
	}
	return r.Client.RawDo(method, path, q, body)
}

func check(a Assert, doc any, status int, vars map[string]string) error {
	if a.Path == "status" {
		return compare(status, a.Op, a.Value, vars)
	}
	actual, ok := lookup(doc, a.Path)
	if !ok {
		if a.Op == "not_exists" {
			return nil
		}
		return fmt.Errorf("字段 %s 不存在", a.Path)
	}
	if a.Op == "not_exists" {
		return fmt.Errorf("字段 %s 不应存在", a.Path)
	}
	return compare(actual, a.Op, a.Value, vars)
}

func compare(actual any, op string, expected any, vars map[string]string) error {
	exp := resolveValue(expected, vars)

	switch op {
	case "", "eq":
		if !equalValue(actual, exp) {
			return fmt.Errorf("期望 %v，实际 %v", exp, actual)
		}
	case "ne":
		if equalValue(actual, exp) {
			return fmt.Errorf("期望不等于 %v，实际 %v", exp, actual)
		}
	case "gt", "gte", "lt", "lte":
		a, ok1 := toFloat(actual)
		e, ok2 := toFloat(exp)
		if !ok1 || !ok2 {
			return fmt.Errorf("需要数值比较，实际 %v", actual)
		}
		ok := false
		switch op {
		case "gt":
			ok = a > e
		case "gte":
			ok = a >= e
		case "lt":
			ok = a < e
		case "lte":
			ok = a <= e
		}
		if !ok {
			return fmt.Errorf("期望 %s %v，实际 %v", op, e, a)
		}
	case "len_eq", "len_gt", "len_gte", "len_lt":
		l, ok := lengthOf(actual)
		if !ok {
			return fmt.Errorf("字段不是数组或字符串，无法取长度：%v", actual)
		}
		e, ok := toFloat(exp)
		if !ok {
			return fmt.Errorf("期望值不是数字：%v", exp)
		}
		pass := false
		switch op {
		case "len_eq":
			pass = float64(l) == e
		case "len_gt":
			pass = float64(l) > e
		case "len_gte":
			pass = float64(l) >= e
		case "len_lt":
			pass = float64(l) < e
		}
		if !pass {
			return fmt.Errorf("期望长度 %s %v，实际 %d", strings.TrimPrefix(op, "len_"), e, l)
		}
	case "not_empty":
		if isEmptyValue(actual) {
			return fmt.Errorf("期望非空，实际为空")
		}
	case "contains":
		s, ok := actual.(string)
		if !ok {
			return fmt.Errorf("字段不是字符串，无法判断包含")
		}
		if !strings.Contains(s, toString(exp)) {
			return fmt.Errorf("期望包含 %q，实际 %q", toString(exp), s)
		}
	case "in":
		arr, ok := exp.([]any)
		if !ok {
			return fmt.Errorf("in 的期望值必须是数组")
		}
		for _, item := range arr {
			if equalValue(actual, item) {
				return nil
			}
		}
		return fmt.Errorf("期望在 %v 中，实际 %v", arr, actual)
	default:
		return fmt.Errorf("不支持的断言操作 %q", op)
	}
	return nil
}

func resolveValue(v any, vars map[string]string) any {
	if s, ok := v.(string); ok && strings.Contains(s, "${") {
		return subst(s, vars)
	}
	return v
}

func subst(s string, vars map[string]string) string {
	if !strings.Contains(s, "${") {
		return s
	}
	for k, v := range vars {
		s = strings.ReplaceAll(s, "${"+k+"}", v)
	}
	return s
}

func substAny(v any, vars map[string]string) any {
	switch t := v.(type) {
	case string:
		return subst(t, vars)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = substAny(val, vars)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = substAny(val, vars)
		}
		return out
	}
	return v
}

// lookup 支持 total / rows / rows[0].deviceId / a.b[1].c 形式的路径。
func lookup(doc any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	if path == "" || path == "$" {
		return doc, true
	}
	path = strings.TrimPrefix(path, "$.")
	cur := doc
	for _, seg := range strings.Split(path, ".") {
		name, idxs := parseSeg(seg)
		if name != "" {
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			cur, ok = m[name]
			if !ok {
				return nil, false
			}
		}
		for _, idx := range idxs {
			arr, ok := cur.([]any)
			if !ok || idx < 0 || idx >= len(arr) {
				return nil, false
			}
			cur = arr[idx]
		}
	}
	return cur, true
}

func parseSeg(seg string) (string, []int) {
	name := seg
	var idxs []int
	if i := strings.IndexByte(seg, '['); i >= 0 {
		name = seg[:i]
		rest := seg[i:]
		for len(rest) > 0 {
			open := strings.IndexByte(rest, '[')
			closeIdx := strings.IndexByte(rest, ']')
			if open < 0 || closeIdx < 0 || closeIdx < open {
				break
			}
			n, err := strconv.Atoi(rest[open+1 : closeIdx])
			if err == nil {
				idxs = append(idxs, n)
			}
			rest = rest[closeIdx+1:]
		}
	}
	return name, idxs
}

func toString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		if t == math.Trunc(t) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	default:
		return fmt.Sprintf("%v", t)
	}
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	}
	return 0, false
}

func equalValue(a, b any) bool {
	if af, ok := toFloat(a); ok {
		if bf, ok2 := toFloat(b); ok2 {
			return af == bf
		}
	}
	return toString(a) == toString(b)
}

func lengthOf(v any) (int, bool) {
	switch t := v.(type) {
	case []any:
		return len(t), true
	case string:
		return len([]rune(t)), true
	case map[string]any:
		return len(t), true
	}
	return 0, false
}

func isEmptyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(t) == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}
