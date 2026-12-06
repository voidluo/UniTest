// Package mdm 是辰尧 CY-UEM 管理台的 API 客户端。
//
// 登录链：loginPageInfo(randomKey/randomVal) -> RSA(randomVal+密码) -> POST /mdm/login -> accessToken(JWT)
// 业务接口统一使用 Authorization: Bearer <token>。
package mdm

import (
	"bytes"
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
	"sync"
	"time"
)

const browserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// 内置公钥仅作兜底；运行时优先从 /js/common/util.js 动态读取。
const fallbackPublicKey = "MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQDnT734M3vPLiQTgyOew4VOclY25r5BDsNNhJKIOaoTHA7hwU416gXauuKmFZX525JSvm2r9C3wozy4dvbDESfghztzYK3x2nMHosuh1R3JPrbCfb3e5qJmV/Ai/hEYMWtSh+lP1OzFpZPyKaw6Wz0o//GEu13Y8+UhugTEtdCkmQIDAQAB"

var pubKeyRe = regexp.MustCompile(`publicKey\s*=\s*["']([^"']{40,})["']`)

type Config struct {
	BaseURL  string
	Tenant   string
	Username string
	Password string
}

type Client struct {
	cfg      Config
	http     *http.Client
	mu       sync.RWMutex
	token    string
	platform string
}

func New(cfg Config) *Client {
	return &Client{
		cfg: cfg,
		http: &http.Client{
			Timeout: 12 * time.Second,
			Transport: &http.Transport{
				Proxy:           http.ProxyFromEnvironment,
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
			},
		},
	}
}

// SetTimeout 调整单次请求超时；仅在启动执行前调用，避免并发改写。
func (c *Client) SetTimeout(d time.Duration) {
	if d > 0 {
		c.http.Timeout = d
	}
}

type APIError struct {
	Status int
	Code   int
	Msg    string
}

func (e *APIError) Error() string {
	switch {
	case e.Code != 0 && e.Msg != "":
		return fmt.Sprintf("HTTP %d errorCode=%d %s", e.Status, e.Code, e.Msg)
	case e.Code != 0:
		return fmt.Sprintf("HTTP %d errorCode=%d", e.Status, e.Code)
	case e.Msg != "":
		return fmt.Sprintf("HTTP %d %s", e.Status, e.Msg)
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

func newAPIError(status int, raw []byte) error {
	var body struct {
		ErrorCode int    `json:"errorCode"`
		ErrorMsg  string `json:"errorMsg"`
	}
	if json.Unmarshal(raw, &body) == nil && (body.ErrorCode != 0 || body.ErrorMsg != "") {
		return &APIError{Status: status, Code: body.ErrorCode, Msg: humanError(body.ErrorCode, body.ErrorMsg)}
	}
	msg := http.StatusText(status)
	if len(raw) > 0 && raw[0] == '<' {
		msg += "（返回 HTML 错误页，接口路径可能不存在）"
	}
	return &APIError{Status: status, Msg: msg}
}

func humanError(code int, msg string) string {
	switch code {
	case 100:
		return "安全令牌校验失败（公钥可能已更换）"
	case 104:
		return "账号不存在或已停用"
	case 109:
		return "缺少必填参数"
	case 112:
		return "参数不完整"
	case 167:
		return "IP 已被锁定"
	case 168:
		return "需要图形验证码"
	case 465:
		return "密码错误或账号被锁定"
	}
	return msg
}

func (c *Client) BaseURL() string { return c.cfg.BaseURL }

func (c *Client) Platform() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.platform
}

func (c *Client) Token() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.token
}

func (c *Client) invalidate() {
	c.mu.Lock()
	c.token = ""
	c.mu.Unlock()
}

func (c *Client) newRequest(method, path string, q url.Values, body io.Reader, contentType string) (*http.Request, error) {
	u := strings.TrimRight(c.cfg.BaseURL, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequest(method, u, body)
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

func (c *Client) fetchPublicKey() string {
	req, err := c.newRequest(http.MethodGet, "/js/common/util.js", nil, nil, "")
	if err != nil {
		return ""
	}
	resp, err := c.http.Do(req)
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

// Login 强制重新登录并刷新 token。
func (c *Client) Login() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loginLocked()
}

// loginLocked 必须在持有 c.mu 写锁时调用。
func (c *Client) loginLocked() error {
	pub := c.fetchPublicKey()
	if pub == "" {
		pub = fallbackPublicKey
	}
	webToken, err := rsaEncrypt(pub, "cncyTech")
	if err != nil {
		return fmt.Errorf("生成 webToken 失败: %w", err)
	}

	q := url.Values{"tenantId": {c.cfg.Tenant}, "webToken": {webToken}}
	req, err := c.newRequest(http.MethodGet, "/mdm/settings/personality/loginPageInfo", q, nil, "")
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接管理台: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	var info struct {
		RandomKey         string `json:"randomKey"`
		RandomVal         string `json:"randomVal"`
		AdminPlatformName string `json:"adminPlatformName"`
		ErrorCode         int    `json:"errorCode"`
		ErrorMsg          string `json:"errorMsg"`
	}
	_ = json.Unmarshal(raw, &info)
	if resp.StatusCode == http.StatusNotFound {
		return &APIError{Status: 404, Msg: "管理台后端 /mdm 未就绪"}
	}
	if info.RandomKey == "" {
		return &APIError{Status: resp.StatusCode, Code: info.ErrorCode, Msg: humanError(info.ErrorCode, info.ErrorMsg)}
	}

	encPwd, err := rsaEncrypt(pub, info.RandomVal+c.cfg.Password)
	if err != nil {
		return fmt.Errorf("密码加密失败: %w", err)
	}
	form := url.Values{
		"loginId":   {c.cfg.Username},
		"password":  {encPwd},
		"tenantId":  {c.cfg.Tenant},
		"randomKey": {info.RandomKey},
	}
	loginReq, err := c.newRequest(http.MethodPost, "/mdm/login", nil, strings.NewReader(form.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return err
	}
	res, err := c.http.Do(loginReq)
	if err != nil {
		return fmt.Errorf("登录请求失败: %w", err)
	}
	defer res.Body.Close()
	raw, _ = io.ReadAll(io.LimitReader(res.Body, 1<<20))

	var out struct {
		AccessToken string `json:"accessToken"`
		ErrorCode   int    `json:"errorCode"`
		ErrorMsg    string `json:"errorMsg"`
	}
	_ = json.Unmarshal(raw, &out)
	if out.AccessToken == "" {
		return &APIError{Status: res.StatusCode, Code: out.ErrorCode, Msg: humanError(out.ErrorCode, out.ErrorMsg)}
	}

	// 调用方已持有写锁，这里不再加锁
	c.token = out.AccessToken
	c.platform = info.AdminPlatformName
	return nil
}

func (c *Client) ensureToken() error {
	c.mu.RLock()
	ok := c.token != ""
	c.mu.RUnlock()
	if ok {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" {
		return nil
	}
	return c.loginLocked()
}

func (c *Client) roundTrip(method, path string, q url.Values, body any) (*http.Response, []byte, error) {
	var reader io.Reader
	contentType := ""
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, nil, err
		}
		reader = strings.NewReader(string(b))
		contentType = "application/json"
	}
	req, err := c.newRequest(method, path, q, reader, contentType)
	if err != nil {
		return nil, nil, err
	}
	if tok := c.Token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	resp.Body.Close()
	return resp, raw, nil
}

// Do 发起带鉴权的请求，token 失效时自动重登一次。
func (c *Client) Do(method, path string, q url.Values, body, out any) error {
	if err := c.ensureToken(); err != nil {
		return err
	}
	resp, raw, err := c.roundTrip(method, path, q, body)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		c.invalidate()
		if err := c.ensureToken(); err != nil {
			return err
		}
		resp, raw, err = c.roundTrip(method, path, q, body)
		if err != nil {
			return err
		}
	}
	if resp.StatusCode >= 400 {
		return newAPIError(resp.StatusCode, raw)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("响应解析失败（HTTP %d，路径 %s）: %v；片段: %.120s",
			resp.StatusCode, path, err, string(raw))
	}
	return nil
}

// RawDo 返回解析后的任意 JSON 与 HTTP 状态码，供规则引擎做声明式断言。
func (c *Client) RawDo(method, path string, q url.Values, body any) (any, int, error) {
	if err := c.ensureToken(); err != nil {
		return nil, 0, err
	}
	resp, raw, err := c.roundTrip(method, path, q, body)
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		c.invalidate()
		if err := c.ensureToken(); err != nil {
			return nil, 0, err
		}
		resp, raw, err = c.roundTrip(method, path, q, body)
		if err != nil {
			return nil, 0, err
		}
	}
	if resp.StatusCode >= 400 {
		return nil, resp.StatusCode, newAPIError(resp.StatusCode, raw)
	}
	// 删除类接口常返回 200 + 空响应体，不能当作解析失败。
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, resp.StatusCode, nil
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("响应不是合法 JSON（HTTP %d）: %.120s", resp.StatusCode, string(raw))
	}
	return doc, resp.StatusCode, nil
}

// DoNoAuth 不携带 token，用于验证未授权访问是否被正确拒绝。
func (c *Client) DoNoAuth(path string) (int, error) {
	req, err := c.newRequest(http.MethodGet, path, nil, nil, "")
	if err != nil {
		return 0, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, nil
}
