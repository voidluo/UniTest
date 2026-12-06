package main

// 连接配置：网站地址 / 租户 / 用户名 / 密码。
// 落盘时密码只存密文（Windows DPAPI），明文仅存在于进程内存；接口从不回传密码。
import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	defaultBaseURL = ""
	defaultTenant  = "mdm"
)

type storedConfig struct {
	BaseURL     string `json:"baseURL"`
	Tenant      string `json:"tenant"`
	Username    string `json:"username"`
	PasswordEnc string `json:"passwordEnc,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

type configStore struct {
	mu        sync.RWMutex
	path      string
	baseURL   string
	tenant    string
	username  string
	password  string
	updatedAt string
}

type publicConfig struct {
	BaseURL       string `json:"baseURL"`
	Tenant        string `json:"tenant"`
	Username      string `json:"username"`
	HasPassword   bool   `json:"hasPassword"`
	ConfigPath    string `json:"configPath"`
	SecureStorage bool   `json:"secureStorage"`
	UpdatedAt     string `json:"updatedAt"`
}

func newConfigStore() (*configStore, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	p := filepath.Join(dir, "UniTest", "config.json")
	s := &configStore{path: p, baseURL: defaultBaseURL, tenant: defaultTenant}

	if b, err := os.ReadFile(p); err == nil {
		var c storedConfig
		if json.Unmarshal(b, &c) == nil {
			if c.BaseURL != "" {
				s.baseURL = c.BaseURL
			}
			if c.Tenant != "" {
				s.tenant = c.Tenant
			}
			s.username = c.Username
			s.updatedAt = c.UpdatedAt
			if c.PasswordEnc != "" {
				if plain, err := unsealSecret(c.PasswordEnc); err == nil {
					s.password = plain
				}
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	// 环境变量可覆盖（便于 CI / 临时调试），且不写回配置文件。
	if v := os.Getenv("UNITEST_BASE_URL"); v != "" {
		s.baseURL = v
	}
	if v := os.Getenv("UNITEST_TENANT"); v != "" {
		s.tenant = v
	}
	if v := os.Getenv("UNITEST_USERNAME"); v != "" {
		s.username = v
	}
	if v := os.Getenv("UNITEST_PASSWORD"); v != "" {
		s.password = v
	}
	return s, nil
}

func (s *configStore) snapshot() publicConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return publicConfig{
		BaseURL:       s.baseURL,
		Tenant:        s.tenant,
		Username:      s.username,
		HasPassword:   s.password != "",
		ConfigPath:    s.path,
		SecureStorage: secureStorage(),
		UpdatedAt:     s.updatedAt,
	}
}

func (s *configStore) view() (baseURL, tenantName, username, password string, hasPassword bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.baseURL, s.tenant, s.username, s.password, s.password != ""
}

func normalizeBaseURL(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", errors.New("网站地址不能为空")
	}
	if !strings.Contains(v, "://") {
		v = "https://" + v
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("网站地址格式不正确，需为 http(s)://host:port")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// update：password 为空表示「不修改已保存密码」，clear=true 表示清除。
func (s *configStore) update(baseURL, tenantName, username, password string, clear bool) error {
	norm, err := normalizeBaseURL(baseURL)
	if err != nil {
		return err
	}
	if strings.TrimSpace(tenantName) == "" {
		tenantName = defaultTenant
	}
	username = strings.TrimSpace(username)

	s.mu.Lock()
	defer s.mu.Unlock()

	pwd := s.password
	switch {
	case clear:
		pwd = ""
	case password != "":
		pwd = password
	}
	enc := ""
	if pwd != "" {
		enc, err = sealSecret(pwd)
		if err != nil {
			return err
		}
	}

	c := storedConfig{
		BaseURL:     norm,
		Tenant:      tenantName,
		Username:    username,
		PasswordEnc: enc,
		UpdatedAt:   time.Now().Format("2006-01-02 15:04:05"),
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(s.path, b, 0o600); err != nil {
		return err
	}

	s.baseURL, s.tenant, s.username, s.password = norm, tenantName, username, pwd
	s.updatedAt = c.UpdatedAt
	return nil
}
