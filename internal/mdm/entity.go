package mdm

import (
	"net/http"
	"net/url"
	"strconv"
)

// ListResponse 是管理台列表接口的统一响应形态。
type ListResponse[T any] struct {
	Total int `json:"total"`
	Rows  []T `json:"rows"`
}

type Device struct {
	DeviceID     int    `json:"deviceId"`
	DeviceName   string `json:"deviceName"`
	DeviceNumber string `json:"deviceNumber"`
	LoginID      string `json:"loginId"`
	UserName     string `json:"userName"`
	Status       int    `json:"status"`
	GroupID      int    `json:"groupId"`
	GroupName    string `json:"groupName"`
	SerialNum    string `json:"serialNum"`
}

type User struct {
	ID        int    `json:"id"`
	LoginID   string `json:"loginId"`
	Name      string `json:"name"`
	Mail      string `json:"mail"`
	Mobile    string `json:"mobile"`
	GroupName string `json:"groupName"`
	GroupID   int    `json:"groupId"`
}

type Policy struct {
	ID                 string `json:"id"`
	PayloadDisplayName string `json:"payloadDisplayName"`
	LoginID            string `json:"loginId"`
	// 注意：updateTime 是毫秒时间戳（int64），不是字符串
	UpdateTime   int64  `json:"updateTime"`
	Status       int    `json:"status"`
	PlatformType int    `json:"platformType"`
	PolicyType   int    `json:"policytype"`
	PayloadDesc  string `json:"payloadDescription"`
}

type Label struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Creator     string `json:"creator"`
	Type        int    `json:"type"`
	UpdateTime  string `json:"updateTime"`
}

type License struct {
	EMMLicenseInfo LicenseInfo `json:"emmLicenseInfo"`
}

type LicenseInfo struct {
	LicenseResult bool   `json:"licenseResult"`
	MDM           int    `json:"mdm"`
	MAM           int    `json:"mam"`
	MCM           int    `json:"mcm"`
	DeviceCount   int    `json:"deviceCount"`
	CurrentCount  int    `json:"currentCount"`
	ExpireTime    string `json:"upTime"`
	Industry      string `json:"industry"`
	TerminalType  string `json:"terminalType"`
}

func itoa(v int) string { return strconv.Itoa(v) }

func pageQuery(limit, offset int, extra map[string]string) url.Values {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", itoa(offset))
	}
	for k, v := range extra {
		if v != "" {
			q.Set(k, v)
		}
	}
	return q
}

func (c *Client) Devices(groupID, limit, offset int) (ListResponse[Device], error) {
	extra := map[string]string{}
	if groupID > 0 {
		extra["groupId"] = itoa(groupID)
	}
	var out ListResponse[Device]
	err := c.Do(http.MethodGet, "/mdm/devices", pageQuery(limit, offset, extra), nil, &out)
	return out, err
}

func (c *Client) Users(groupID, limit, offset int) (ListResponse[User], error) {
	if groupID <= 0 {
		groupID = 1
	}
	var out ListResponse[User]
	err := c.Do(http.MethodGet, "/mdm/users", pageQuery(limit, offset, map[string]string{"groupId": itoa(groupID)}), nil, &out)
	return out, err
}

func (c *Client) Policies(limit, offset int) (ListResponse[Policy], error) {
	var out ListResponse[Policy]
	err := c.Do(http.MethodGet, "/mdm/policies", pageQuery(limit, offset, nil), nil, &out)
	return out, err
}

func (c *Client) Labels(limit, offset int) (ListResponse[Label], error) {
	var out ListResponse[Label]
	err := c.Do(http.MethodGet, "/mdm/labels/1/all", pageQuery(limit, offset, nil), nil, &out)
	return out, err
}

func (c *Client) LicenseInfo() (LicenseInfo, error) {
	var out License
	err := c.Do(http.MethodGet, "/mdm/settings/license", nil, nil, &out)
	return out.EMMLicenseInfo, err
}
