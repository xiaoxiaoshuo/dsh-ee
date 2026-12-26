package newapi

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Manager operates only on service-managed accounts. The dedicated non-root
// admin PAT needs profile:read, user:read and user:write. AdminPassword is used
// exclusively for a per-target disable proof.
type Manager struct {
	BaseURL       string
	AdminID       int64
	AdminToken    string
	AdminPassword string
}

var (
	ErrManagerAuth     = errors.New("请检查 New API 专用管理员 ID、角色和访问令牌授权")
	ErrManagedIdentity = errors.New("New API 账号与受管员工身份不符，已停止操作")
	ErrManagedLogin    = errors.New("New API 受管账号无法登录，请检查密码登录、验证码和多因素认证策略")
	ErrManagedToken    = errors.New("New API 受管令牌不可用或名称重复，请检查令牌状态")
	ErrDisableProof    = errors.New("New API 不允许密码验证或操作验证失败，请检查专用管理员的验证方式")
	errPanelRequest    = errors.New("New API 服务请求失败，请检查服务连接并核对操作结果")
	errEncryption      = errors.New("New API 密码加密配置无效或已变化，请检查后重试")
	errCreateManaged   = errors.New("New API 受管账号未确认创建成功，请检查授权及账号冲突")
	errDisableManaged  = errors.New("New API 受管账号未确认停用，请核对账号状态")
	markerFormat       = regexp.MustCompile("^ee[A-Za-z0-9]{18}$")
	sessionIDFormat    = regexp.MustCompile("^[A-Za-z0-9-]{1,80}$")
)

type panelUser struct {
	ID          int64   `json:"id"`
	Username    string  `json:"username"`
	DisplayName string  `json:"display_name"`
	Role        int     `json:"role"`
	Status      int     `json:"status"`
	DeletedAt   *string `json:"DeletedAt"`
}

func (u panelUser) matches(username, marker string) bool {
	return u.ID > 0 && u.Username == username && u.DisplayName == marker && u.Role == 1 && u.DeletedAt == nil && (u.Status == 1 || u.Status == 2)
}

func (c *panelClient) checkAdmin(ctx context.Context) error {
	// rc.53 authenticates the PAT itself, not the New-Api-User header.
	var u panelUser
	if err := c.call(ctx, c.admin, http.MethodGet, "/api/user/self", nil, &u, ErrManagerAuth); err != nil {
		return err
	}
	if u.ID != c.admin.id || u.Role != 10 || u.Status != 1 || u.DeletedAt != nil {
		return ErrManagerAuth
	}
	return nil
}

func (c *panelClient) lookup(ctx context.Context, username, marker string, knownID int64) (panelUser, error) {
	if knownID == 0 {
		// Search also matches IDs, emails, display names and substrings.
		err := panelPages(ctx, c, c.admin, "/api/user/search?keyword="+username+"&", ErrManagerAuth, func(u panelUser) error {
			if u.ID <= 0 || u.Username == "" {
				return errResponse
			}
			if u.Username != username {
				return nil
			}
			if knownID != 0 || !u.matches(username, marker) {
				return ErrManagedIdentity
			}
			knownID = u.ID
			return nil
		})
		if err != nil || knownID == 0 {
			return panelUser{}, err
		}
	}
	var u panelUser
	if err := c.call(ctx, c.admin, http.MethodGet, "/api/user/"+strconv.FormatInt(knownID, 10), nil, &u, ErrManagedIdentity); err != nil {
		return panelUser{}, err
	}
	if u.ID != knownID || !u.matches(username, marker) {
		return panelUser{}, ErrManagedIdentity
	}
	return u, nil
}

// Provision creates or recovers an employee's account and returns its inference
// key. The caller must first persist a unique per-account marker and random
// password, then serialize attempts across instances. On ambiguous writes,
// retry with that same pair only. Existing passwords are never reset.
func (m *Manager) Provision(ctx context.Context, employeeID int64, marker, password string) (userID, tokenID int64, key string, err error) {
	if len(password) != 43 {
		return 0, 0, "", ErrManagedIdentity
	}
	raw, decodeErr := base64.RawURLEncoding.Strict().DecodeString(password)
	if decodeErr != nil || len(raw) != 32 {
		return 0, 0, "", ErrManagedIdentity
	}
	c, err := m.client(employeeID, marker)
	if err != nil {
		return 0, 0, "", err
	}
	defer c.http.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, lifecycleBudget)
	defer cancel()
	if err = c.checkAdmin(ctx); err != nil {
		return 0, 0, "", err
	}
	username := strconv.FormatInt(employeeID, 10)
	u, err := c.lookup(ctx, username, marker, 0)
	if err != nil {
		return 0, 0, "", err
	}
	if u.ID != 0 && u.Status != 1 {
		return 0, 0, "", ErrManagedIdentity
	}

	// Check policy before creating any account. A challenge or disabled password
	// login is a hard stop; do not attempt challenge completion or policy changes.
	var policy struct {
		PasswordLogin bool  `json:"password_login_enabled"`
		Turnstile     *bool `json:"turnstile_check"`
		Encryption    *bool `json:"password_login_encryption_enabled"`
	}
	if err = c.call(ctx, panelAuth{}, http.MethodGet, "/api/status", nil, &policy, ErrManagedLogin); err != nil {
		return 0, 0, "", err
	}
	if !policy.PasswordLogin || policy.Turnstile == nil || *policy.Turnstile || policy.Encryption == nil {
		return 0, 0, "", ErrManagedLogin
	}
	login, err := c.passwordFields(ctx, password, *policy.Encryption)
	if err != nil {
		return 0, 0, "", err
	}
	if u.ID == 0 {
		// CreateUser takes the generated password directly, ignores balance fields
		// and returns no user ID. Resolve the ID using both username and marker.
		payload := map[string]any{"username": username, "display_name": marker, "password": password, "role": 1}
		if err = c.call(ctx, c.admin, http.MethodPost, "/api/user/", payload, nil, errCreateManaged); err != nil {
			return 0, 0, "", err
		}
		u, err = c.lookup(ctx, username, marker, 0)
		if err != nil {
			return 0, 0, "", err
		}
		if u.ID == 0 || u.Status != 1 {
			return 0, 0, "", errCreateManaged
		}
	}

	login["username"] = username
	var session struct {
		Token     string    `json:"access_token"`
		TokenType string    `json:"token_type"`
		User      panelUser `json:"user"`
		Session   struct {
			SID     string `json:"sid"`
			Current bool   `json:"current"`
		} `json:"session"`
	}
	if err = c.call(ctx, panelAuth{}, http.MethodPost, "/api/user/login", login, &session, ErrManagedLogin); err != nil {
		return 0, 0, "", err
	}
	if session.Token == "" || session.TokenType != "Bearer" || !session.Session.Current || !sessionIDFormat.MatchString(session.Session.SID) {
		return 0, 0, "", ErrManagedLogin
	}
	if session.User.ID != u.ID || !session.User.matches(username, marker) || session.User.Status != 1 {
		return 0, 0, "", ErrManagedIdentity
	}
	employee := panelAuth{id: u.ID, token: session.Token}
	// Revoke only the current short-lived login, even if the caller cancels.
	// No refresh cookie is retained and no pre-existing sessions are touched.
	defer func() {
		cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer done()
		_ = c.call(cleanup, employee, http.MethodDelete, "/api/user/sessions/"+session.Session.SID, nil, nil, errPanelRequest)
	}()
	tokenID, key, err = c.modelKey(ctx, employee, marker)
	if err != nil {
		return 0, 0, "", err
	}
	return u.ID, tokenID, key, nil
}

func (c *panelClient) modelKey(ctx context.Context, employee panelAuth, marker string) (int64, string, error) {
	type token struct {
		ID      int64  `json:"id"`
		Owner   int64  `json:"user_id"`
		Name    string `json:"name"`
		Status  int    `json:"status"`
		Expires int64  `json:"expired_time"`
	}
	var id int64
	find := func() error {
		return panelPages(ctx, c, employee, "/api/token/?", ErrManagedToken, func(t token) error {
			if t.Owner != employee.id {
				return ErrManagedToken
			}
			if t.Name != marker {
				return nil
			}
			if id != 0 || t.ID <= 0 || t.Status != 1 || (t.Expires != -1 && t.Expires <= time.Now().Unix()) {
				return ErrManagedToken
			}
			id = t.ID
			return nil
		})
	}
	if err := find(); err != nil {
		return 0, "", err
	}
	if id == 0 {
		// No separate token cap. New API account balance and EE limits still apply.
		create := map[string]any{"name": marker, "expired_time": -1, "unlimited_quota": true, "allow_user_quota_query": false}
		if err := c.call(ctx, employee, http.MethodPost, "/api/token/", create, nil, ErrManagedToken); err != nil {
			return 0, "", err
		}
		if err := find(); err != nil {
			return 0, "", err
		}
		if id == 0 {
			return 0, "", ErrManagedToken
		}
	}
	var revealed struct {
		Key string `json:"key"`
	}
	if err := c.call(ctx, employee, http.MethodPost, "/api/token/"+strconv.FormatInt(id, 10)+"/key", nil, &revealed, ErrManagedToken); err != nil {
		return 0, "", err
	}
	raw := strings.TrimPrefix(revealed.Key, "sk-")
	if len(raw) != 48 || !keyFormat.MatchString(raw) {
		return 0, "", ErrManagedToken
	}
	return id, "sk-" + raw, nil
}

// Disable acts only on an exact employee and marker match. A zero remote ID
// means a create request may have been interrupted before EE recorded the ID.
func (m *Manager) Disable(ctx context.Context, employeeID, knownRemoteID int64, marker string) error {
	if knownRemoteID < 0 {
		return ErrManagedIdentity
	}
	c, err := m.client(employeeID, marker)
	if err != nil {
		return err
	}
	defer c.http.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, lifecycleBudget)
	defer cancel()
	if err = c.checkAdmin(ctx); err != nil {
		return err
	}
	username := strconv.FormatInt(employeeID, 10)
	u, err := c.lookup(ctx, username, marker, knownRemoteID)
	if err != nil || u.ID == 0 || u.Status == 2 {
		return err
	}
	if m.AdminPassword == "" || !utf8.ValidString(m.AdminPassword) || utf8.RuneCountInString(m.AdminPassword) > 128 {
		return ErrDisableProof
	}
	const scope = "admin.user.manage"
	var policy struct {
		Scope      string `json:"scope"`
		Encryption *bool  `json:"password_encryption_enabled"`
		Methods    []struct {
			Method    string `json:"method"`
			Available bool   `json:"available"`
		} `json:"methods"`
	}
	if err = c.call(ctx, c.admin, http.MethodGet, "/api/verify/methods?scope="+scope, nil, &policy, ErrDisableProof); err != nil {
		return err
	}
	if policy.Scope != scope || policy.Encryption == nil || len(policy.Methods) != 1 || policy.Methods[0].Method != "password" || !policy.Methods[0].Available {
		return ErrDisableProof
	}
	verify, err := c.passwordFields(ctx, m.AdminPassword, *policy.Encryption)
	if err != nil {
		return err
	}
	verify["scope"], verify["method"] = scope, "password"
	verify["context"] = map[string]any{"user_id": u.ID, "action": "disable"}
	var proof struct {
		Token   string `json:"proof_token"`
		Scope   string `json:"scope"`
		Method  string `json:"method"`
		Expires int64  `json:"expires_at"`
	}
	if err = c.call(ctx, c.admin, http.MethodPost, "/api/verify", verify, &proof, ErrDisableProof); err != nil {
		return err
	}
	if proof.Scope != scope || proof.Method != "password" || proof.Token == "" || proof.Expires <= time.Now().Unix() {
		return ErrDisableProof
	}
	// Recheck immediately before using the operation-specific single-use proof.
	current, err := c.lookup(ctx, username, marker, u.ID)
	if err != nil || current.Status == 2 {
		return err
	}
	auth := c.admin
	auth.proof = proof.Token
	if err = c.call(ctx, auth, http.MethodPost, "/api/user/manage", map[string]any{"id": u.ID, "action": "disable"}, nil, errDisableManaged); err != nil {
		return err
	}
	after, err := c.lookup(ctx, username, marker, u.ID)
	if err != nil {
		return err
	}
	if after.Status != 2 {
		return errDisableManaged
	}
	return nil
}
