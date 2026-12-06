package main

// 「测试连接」的真实凭据校验：复现管理台登录链，只做登录探测，不改动 MDM 任何数据。
//   loginPageInfo (randomKey/randomVal) -> RSA(randomVal+密码) -> POST /mdm/login -> accessToken
import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// 部分部署的 WAF 对非浏览器 UA 直接返回 404，这里统一伪装成管理台自身的浏览器 UA。
const browserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// 内置公钥仅作兜底；运行时优先从管理台 /js/common/util.js 动态读取，避免版本升级后失效。
const fallbackPublicKey = "MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQDnT734M3vPLiQTgyOew4VOclY25r5BDsNNhJKIOaoTHA7hwU416gXauuKmFZX525JSvm2r9C3wozy4dvbDESfghztzYK3x2nMHosuh1R3JPrbCfb3e5qJmV/Ai/hEYMWtSh+lP1OzFpZPyKaw6Wz0o//GEu13Y8+UhugTEtdCkmQIDAQAB"

var pubKeyRe = regexp.MustCompile(`publicKey\s*=\s*["']([^"']{40,})["']`)

type connResult struct {
	OK        bool   `json:"ok"`
	Message   string `json:"message"`
	Stage     string `json:"stage,omitempty"`
	ErrorCode int    `json:"errorCode,omitempty"`
	Platform  string `json:"platform,omitempty"`
	License   string `json:"license,omitempty"`
	LatencyMs int64  `json:"latencyMs,omitempty"`
}

func mdmClient() *http.Client {
	return &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			// 与浏览器行为一致：有系统代理就走代理，没有则直连
			Proxy: http.ProxyFromEnvironment,
			// 管理台普遍使用自签证书
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
		},
	}
}

func mdmRequest(method, urlStr, contentType string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequest(method, urlStr, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req, nil
}

func fetchPublicKey(client *http.Client, base string) string {
	req, err := mdmRequest(http.MethodGet, base+"/js/common/util.js", "", nil)
	if err != nil {
		return ""
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return ""
	}
	if m := pubKeyRe.FindSubmatch(b); len(m) == 2 {
		return string(m[1])
	}
	return ""
}

func rsaEncrypt(pubB64, text string) (string, error) {
	der, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubB64))
	if err != nil {
		return "", err
	}
	pub, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return "", err
	}
	key, ok := pub.(*rsa.PublicKey)
	if !ok {
		return "", errors.New("不是 RSA 公钥")
	}
	cipher, err := rsa.EncryptPKCS1v15(rand.Reader, key, []byte(text))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(cipher), nil
}

func explainLoginError(code int, msg string) string {
	switch code {
	case 100:
		return "安全令牌校验失败（管理台公钥可能已更换）"
	case 104:
		return "账号不存在或已停用"
	case 167:
		return "IP 已被锁定，连续失败会触发此限制，请稍后再试"
	case 168:
		return "需要图形验证码，请先在浏览器完成一次登录"
	case 465:
		return "密码错误或账号被锁定"
	case 473:
		return "剩余尝试次数不足"
	}
	if msg != "" {
		return msg
	}
	return fmt.Sprintf("登录失败（errorCode=%d）", code)
}

func testConnection(base, tenantName, username, password string) connResult {
	start := time.Now()
	latency := func() int64 { return time.Since(start).Milliseconds() }
	client := mdmClient()

	pub := fetchPublicKey(client, base)
	if pub == "" {
		pub = fallbackPublicKey
	}
	webToken, err := rsaEncrypt(pub, "cncyTech")
	if err != nil {
		return connResult{OK: false, Stage: "rsa", Message: "公钥解析失败：" + err.Error(), LatencyMs: latency()}
	}

	q := url.Values{"tenantId": {tenantName}, "webToken": {webToken}}
	req, err := mdmRequest(http.MethodGet, base+"/mdm/settings/personality/loginPageInfo?"+q.Encode(), "", nil)
	if err != nil {
		return connResult{OK: false, Stage: "prepare", Message: err.Error(), LatencyMs: latency()}
	}
	resp, err := client.Do(req)
	if err != nil {
		return connResult{OK: false, Stage: "prepare", Message: "无法连接管理台：" + err.Error(), LatencyMs: latency()}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return connResult{
			OK: false, Stage: "prepare", ErrorCode: 404, LatencyMs: latency(),
			Message: "管理台后端 /mdm 未就绪（HTTP 404）：请确认管理台服务已启动、地址与端口正确",
		}
	}

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var info struct {
		RandomKey         string `json:"randomKey"`
		RandomVal         string `json:"randomVal"`
		AdminPlatformName string `json:"adminPlatformName"`
		ErrorCode         int    `json:"errorCode"`
		ErrorMsg          string `json:"errorMsg"`
	}
	_ = json.Unmarshal(raw, &info)
	if resp.StatusCode != http.StatusOK || info.RandomKey == "" {
		msg := info.ErrorMsg
		if msg == "" {
			msg = fmt.Sprintf("获取登录参数失败（HTTP %d）", resp.StatusCode)
		}
		return connResult{OK: false, Stage: "prepare", Message: msg, ErrorCode: info.ErrorCode, LatencyMs: latency()}
	}

	encPwd, err := rsaEncrypt(pub, info.RandomVal+password)
	if err != nil {
		return connResult{OK: false, Stage: "rsa", Message: "密码加密失败：" + err.Error(), LatencyMs: latency()}
	}
	form := url.Values{
		"loginId":   {username},
		"password":  {encPwd},
		"tenantId":  {tenantName},
		"randomKey": {info.RandomKey},
	}
	loginReq, err := mdmRequest(http.MethodPost, base+"/mdm/login", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		return connResult{OK: false, Stage: "login", Message: err.Error(), LatencyMs: latency()}
	}

	res, err := client.Do(loginReq)
	if err != nil {
		return connResult{OK: false, Stage: "login", Message: "登录请求失败：" + err.Error(), LatencyMs: latency()}
	}
	defer res.Body.Close()
	raw, _ = io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var out struct {
		AccessToken string `json:"accessToken"`
		ErrorCode   int    `json:"errorCode"`
		ErrorMsg    string `json:"errorMsg"`
		License     struct {
			DeviceCount  int `json:"deviceCount"`
			CurrentCount int `json:"currentCount"`
		} `json:"lincenseInfoKey"`
	}
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode != http.StatusOK || out.AccessToken == "" {
		return connResult{
			OK: false, Stage: "login", ErrorCode: out.ErrorCode,
			Message: explainLoginError(out.ErrorCode, out.ErrorMsg), LatencyMs: latency(),
		}
	}

	return connResult{
		OK: true, Message: "连接成功，凭据有效",
		Platform:  info.AdminPlatformName,
		License:   fmt.Sprintf("设备授权 %d/%d", out.License.CurrentCount, out.License.DeviceCount),
		LatencyMs: latency(),
	}
}
