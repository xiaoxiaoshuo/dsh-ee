package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/hikariming/dsh-ee/server/internal/feishu"
	"github.com/hikariming/dsh-ee/server/internal/oidc"
	"github.com/hikariming/dsh-ee/server/internal/store"
)

// CasdoorStaff 由部署端单独配置。飞书登录应用与旧版 DSH 直连应用的 open_id 不通用。
// 部署密钥均不进入浏览器、OIDC 管理接口或数据库设置。
type CasdoorStaff struct {
	Organization      string
	Issuer            string
	Name              string
	ClientID          string
	ClientSecret      string `json:"-"`
	FeishuAppID       string
	FeishuAppSecret   string             `json:"-"`
	FeishuOffboarding *FeishuOffboarding `json:"-"`
	AutoCreate        bool
}

// LoadCasdoorStaff 仅空路径表示未启用。配置错误时不允许回退到其他自动建号路径。
func LoadCasdoorStaff(path string) (*CasdoorStaff, error) {
	if path == "" {
		return nil, nil
	}
	bad := errors.New("员工统一登录配置无效，请核对 Casdoor 与飞书应用配置")
	f, err := os.Open(path)
	if err != nil {
		return nil, bad
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(b) > 16384 {
		return nil, bad
	}
	var in struct {
		CasdoorStaff
		CasSecret   string             `json:"clientSecret"`
		AppSecret   string             `json:"feishuAppSecret"`
		Offboarding *FeishuOffboarding `json:"feishuOffboarding"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || d.Decode(&struct{}{}) != io.EOF {
		return nil, bad
	}
	c := &in.CasdoorStaff
	c.ClientSecret, c.FeishuAppSecret = in.CasSecret, in.AppSecret
	if in.Offboarding != nil && !in.Offboarding.valid() {
		return nil, bad
	}
	c.FeishuOffboarding = in.Offboarding
	c.Issuer = strings.TrimSuffix(c.Issuer, "/")
	for _, v := range []string{c.Issuer, c.Organization, c.ClientID, c.ClientSecret, c.FeishuAppID, c.FeishuAppSecret} {
		if v == "" || strings.ContainsAny(v, " \t\r\n\x00") {
			return nil, bad
		}
	}
	if c.Name == "" {
		c.Name = "员工统一登录"
	}
	u, e := url.Parse(c.Issuer)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || c.Issuer != "https://"+u.Host || c.loginConfig().Validate() != "" {
		return nil, bad
	}
	return c, nil
}

func (c *CasdoorStaff) loginConfig() *oidc.Config {
	return &oidc.Config{Enabled: true, Name: c.Name, Preset: "custom", Issuer: c.Issuer, ClientID: c.ClientID, ClientSecret: c.ClientSecret,
		UsernameClaim: "name", NameClaim: "displayName", Scopes: "profile", AutoCreate: c.AutoCreate, RoleMappings: []oidc.RoleMapping{}}
}

func staffEndpoints(p *oidc.Provider, issuer string) bool {
	if p == nil || strings.TrimSuffix(p.Issuer, "/") != issuer {
		return false
	}
	for _, v := range []string{p.AuthURL, p.TokenURL, p.JWKSURL} {
		u, err := url.Parse(v)
		if err != nil || u.User != nil || u.Fragment != "" || u.Scheme+"://"+u.Host != issuer || u.Path == "" {
			return false
		}
	}
	return true
}

func (c *CasdoorStaff) identity(claims oidc.Claims) (store.CasdoorIdentity, bool) {
	// 这里只接收 Exchange 完成签名、签发方、aud、时效与 nonce 校验后的原始声明。
	var id store.CasdoorIdentity
	sub, _ := claims["sub"].(string)
	lark, _ := claims["lark"].(string)
	name, _ := claims["name"].(string)
	if claims["owner"] != c.Organization || claims["tokenType"] != "id-token" ||
		sub == "" || strings.TrimSpace(sub) != sub || strings.ContainsRune(sub, 0) ||
		!strings.HasPrefix(lark, "ou_") || len(lark) <= 3 || len(lark) > 128 ||
		claims["isDeleted"] == true || claims["isForbidden"] == true || claims["isGuest"] == true {
		return id, false
	}
	if azp, present := claims["azp"]; present && azp != c.ClientID {
		return id, false
	}
	if aud, ok := claims["aud"].([]any); ok && len(aud) > 1 && claims["azp"] != c.ClientID {
		return id, false
	}
	return store.CasdoorIdentity{Subject: sub, Issuer: c.Issuer, FeishuAppID: c.FeishuAppID, FeishuOpenID: lark, Username: name}, true
}

func (s *Server) staffFailure(w http.ResponseWriter, r *http.Request, next, reason, message string) {
	s.auditAs(r, nil, auditLoginFailed, "", map[string]any{"via": "casdoor", "reason": reason})
	staffSetupError(w, r, next, message)
}

func (s *Server) finishStaffLogin(w http.ResponseWriter, r *http.Request, cfg *oidc.Config, claims oidc.Claims, next string) {
	staff := s.opts.Casdoor
	id, ok := staff.identity(claims)
	if !ok {
		s.staffFailure(w, r, next, "staff_identity", "请使用已绑定本企业飞书的员工账号登录")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	client := feishu.NewClient("", staff.FeishuAppID, staff.FeishuAppSecret, s.oidcHTTP().HTTP)
	emp, err := client.LookupActiveEmployee(ctx, id.FeishuOpenID)
	if errors.Is(err, feishu.ErrEmployeeDenied) {
		s.staffFailure(w, r, next, "directory_denied", "未能确认飞书在职状态或部门，请联系管理员核对通讯录授权")
		return
	}
	if err != nil {
		s.staffFailure(w, r, next, "directory_unavailable", "飞书通讯录暂时不可用，请稍后再试")
		return
	}
	id.DisplayName = emp.Name
	depts := make([]string, 0, len(emp.Departments))
	for _, dept := range emp.Departments {
		depts = append(depts, dept.Name)
	}
	id.Department = strings.Join(depts, " / ")
	u, created, err := s.store.ProvisionCasdoor(r.Context(), id, cfg.AutoCreate)
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.staffFailure(w, r, next, "not_provisioned", "尚未开通员工账号，请联系管理员")
	case errors.Is(err, store.ErrConflict):
		s.staffFailure(w, r, next, "identity_conflict", "员工账号已停用或身份存在冲突，请联系管理员核实")
	case err != nil:
		s.staffFailure(w, r, next, "provision_failed", "开通员工账号失败，请稍后再试或联系管理员")
	default:
		s.issueOIDCSession(w, r, u, created, next, "casdoor")
	}
}
