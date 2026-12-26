// Package newapi verifies a New API employee account and retrieves its model
// credential. The caller supplies a trusted provider URL and a one-time PAT.
package newapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	requestBudget = 10 * time.Second // Shared by all three requests.
	maxResponse   = 1 << 20
)

// Failures can be shown to admins. Never relay a response, URL or HTTP error.
var (
	errBase     = errors.New("New API 地址必须为 HTTPS 或回环、私网 IP 的 HTTP，路径须以 /v1 结尾")
	errCall     = errors.New("New API 请求失败，请核对服务地址、个人访问令牌和授权范围")
	errResponse = errors.New("New API 返回数据无效，请核对服务版本")
	errExpired  = errors.New("New API 模型令牌已过期或不可用")

	hostLabel   = regexp.MustCompile("^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$")
	pathSegment = regexp.MustCompile("^[A-Za-z0-9._~-]+$")
	patFormat   = regexp.MustCompile("^nap_[a-zA-Z0-9_-]+$")
	keyFormat   = regexp.MustCompile("^[a-zA-Z0-9]+$")
)

// ValidateBaseURL accepts a model endpoint only. Its final /v1 is replaced
// with a fixed management path without changing the origin or mounting prefix.
func ValidateBaseURL(baseURL string) error {
	if len(baseURL) > 2048 || strings.ContainsAny(baseURL, "%?#\\") {
		return errBase
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.User != nil || u.Opaque != "" || u.RawPath != "" ||
		u.Hostname() == "" || strings.HasSuffix(u.Host, ":") || (u.Scheme != "https" && u.Scheme != "http") {
		return errBase
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return errBase
		}
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Is6() != strings.HasPrefix(u.Host, "[") {
			return errBase
		}
		if u.Scheme == "http" && !ip.IsLoopback() && !ip.IsPrivate() {
			return errBase
		}
	} else {
		// No hostnames over cleartext, even when they currently resolve to a LAN.
		if u.Scheme != "https" || len(host) > 253 || strings.HasPrefix(u.Host, "[") {
			return errBase
		}
		for _, label := range strings.Split(host, ".") {
			if !hostLabel.MatchString(label) {
				return errBase
			}
		}
	}
	path := strings.TrimSuffix(u.Path, "/")
	if !strings.HasSuffix(path, "/v1") {
		return errBase
	}
	for _, segment := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if segment == "." || segment == ".." || !pathSegment.MatchString(segment) {
			return errBase
		}
	}
	return nil
}

func ValidAccessToken(token string) bool {
	return len(token) <= 256 && patFormat.MatchString(token)
}

// ResolveKey is for binding only. The three scoped PAT permissions in
// New API v1.0.0-rc.53 are profile:read, api_key:read and api_key:reveal.
// Only the returned model key should be encrypted and stored by the caller.
func ResolveKey(ctx context.Context, baseURL string, employeeID, newAPIUserID, tokenID int64, accessToken string) (string, error) {
	key, _, err := ResolveEmployeeKey(ctx, baseURL, employeeID, newAPIUserID, tokenID, accessToken)
	return key, err
}

// ResolveEmployeeKey also returns the verified account's display name for
// comparing a managed account marker. Never trust a value from the EE form.
func ResolveEmployeeKey(ctx context.Context, baseURL string, employeeID, newAPIUserID, tokenID int64, accessToken string) (string, string, error) {
	if err := ValidateBaseURL(baseURL); err != nil {
		return "", "", err
	}
	if employeeID <= 0 || newAPIUserID <= 0 || tokenID <= 0 {
		return "", "", errors.New("员工编号、New API 用户 ID 和令牌 ID 必须为正整数")
	}
	if !ValidAccessToken(accessToken) {
		return "", "", errors.New("请填写 New API 个人面板签发的 nap_ 访问令牌")
	}

	ctx, cancel := context.WithTimeout(ctx, requestBudget)
	defer cancel()
	root := strings.TrimSuffix(strings.TrimSuffix(baseURL, "/"), "/v1")
	// A dedicated transport uses no ambient proxy, cookie jar or redirects.
	client := &http.Client{
		Transport:     &http.Transport{MaxResponseHeaderBytes: 64 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()

	call := func(method, path string, data any) error {
		req, err := http.NewRequestWithContext(ctx, method, root+path, nil)
		if err != nil {
			return errBase
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		req.Header.Set("New-Api-User", strconv.FormatInt(newAPIUserID, 10))
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return errCall
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return errCall
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
		if err != nil || len(body) > maxResponse {
			return errResponse
		}
		var result struct {
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return errResponse
		}
		if !result.Success {
			return errCall
		}
		if err := json.Unmarshal(result.Data, data); err != nil {
			return errResponse
		}
		return nil
	}

	var user struct {
		DisplayName string `json:"display_name"`
		ID          int64  `json:"id"`
		Username    string `json:"username"`
		Role        int    `json:"role"`
		Status      int    `json:"status"`
	}
	if err := call(http.MethodGet, "/api/user/self", &user); err != nil {
		return "", "", err
	}
	if user.ID != newAPIUserID || user.Username != strconv.FormatInt(employeeID, 10) || user.Role != 1 || user.Status != 1 {
		return "", "", errors.New("New API 账号必须是启用的普通员工，用户 ID 和员工编号须与绑定信息一致")
	}

	path := "/api/token/" + strconv.FormatInt(tokenID, 10)
	var token struct {
		ID          int64 `json:"id"`
		UserID      int64 `json:"user_id"`
		Status      int   `json:"status"`
		ExpiredTime int64 `json:"expired_time"`
	}
	if err := call(http.MethodGet, path, &token); err != nil {
		return "", "", err
	}
	if token.ID != tokenID || token.UserID != user.ID {
		return "", "", errors.New("New API 模型令牌与员工账号不匹配")
	}
	// New API uses Unix seconds and -1 for no expiry.
	if token.Status != 1 || (token.ExpiredTime != -1 && token.ExpiredTime <= time.Now().Unix()) {
		return "", "", errExpired
	}

	var revealed struct {
		Key string `json:"key"`
	}
	if err := call(http.MethodPost, path+"/key", &revealed); err != nil {
		return "", "", err
	}
	// The list endpoint returns a masked key. The reveal endpoint normally
	// returns the bare key. Accept an already prefixed key without doubling it.
	key := strings.TrimPrefix(revealed.Key, "sk-")
	if len(key) > 128 || !keyFormat.MatchString(key) {
		return "", "", errResponse
	}
	return "sk-" + key, user.DisplayName, nil
}
