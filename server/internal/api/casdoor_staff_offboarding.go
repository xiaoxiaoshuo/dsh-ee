package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hikariming/dsh-ee/server/internal/store"
)

// FeishuOffboarding 必须是签发登录 open_id 的同一个企业自建应用。
// 仅由 LoadCasdoorStaff 载入，不复用旧的飞书直连登录配置。
type FeishuOffboarding struct {
	TenantKey         string `json:"tenantKey"`
	VerificationToken string `json:"verificationToken"`
	EncryptKey        string `json:"encryptKey"`
}

func (c *FeishuOffboarding) valid() bool {
	if c == nil {
		return false
	}
	for _, value := range []string{c.TenantKey, c.VerificationToken, c.EncryptKey} {
		if value == "" || strings.ContainsAny(value, " \r\n\t\x00") {
			return false
		}
	}
	return true
}

type staffFeishuEvent struct {
	Type      string `json:"type"`
	Token     string `json:"token"`
	Challenge string `json:"challenge"`
	Schema    string `json:"schema"`
	Header    struct {
		ID        string `json:"event_id"`
		Type      string `json:"event_type"`
		Created   string `json:"create_time"`
		Token     string `json:"token"`
		AppID     string `json:"app_id"`
		TenantKey string `json:"tenant_key"`
	} `json:"header"`
	Event struct {
		Object struct {
			OpenID string `json:"open_id"`
		} `json:"object"`
	} `json:"event"`
}

// 飞书配置地址时可能不带签名，只准回显通过密文和 Token 校验的 challenge。
// 业务事件必须对原始密文验签，解密、签名或身份不符时统一拒绝。
func (c *CasdoorStaff) verifiedStaffEvent(r *http.Request, body []byte, now time.Time) *staffFeishuEvent {
	cfg := c.FeishuOffboarding
	signed := r.Header.Get("X-Lark-Signature") != ""
	if signed {
		seconds, err := strconv.ParseInt(r.Header.Get("X-Lark-Request-Timestamp"), 10, 64)
		if err != nil || seconds < now.Unix()-300 || seconds > now.Unix()+300 ||
			r.Header.Get("X-Lark-Request-Nonce") == "" || !feishuSignatureOK(r, cfg.EncryptKey, body) {
			return nil
		}
	}
	var envelope struct {
		Encrypt string `json:"encrypt"`
	}
	if json.Unmarshal(body, &envelope) != nil || envelope.Encrypt == "" {
		return nil
	}
	plain, err := feishuDecrypt(cfg.EncryptKey, envelope.Encrypt)
	var ev staffFeishuEvent
	if err != nil || json.Unmarshal(plain, &ev) != nil {
		return nil
	}
	if ev.Type == "url_verification" {
		if ev.Challenge == "" || !feishuTokenOK(cfg.VerificationToken, ev.Token) {
			return nil
		}
		return &ev
	}
	if !signed || ev.Schema != "2.0" || ev.Header.ID == "" || ev.Header.Type == "" ||
		!feishuTokenOK(cfg.VerificationToken, ev.Header.Token) || ev.Header.TenantKey != cfg.TenantKey ||
		ev.Header.AppID == "" || ev.Header.AppID != c.FeishuAppID {
		return nil
	}
	return &ev
}

func (s *Server) handleCasdoorFeishuEvents(w http.ResponseWriter, r *http.Request) {
	staff := s.opts.Casdoor
	if staff == nil || !staff.FeishuOffboarding.valid() {
		http.NotFound(w, r)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无法读取事件")
		return
	}
	now := time.Now()
	ev := staff.verifiedStaffEvent(r, body, now)
	if ev == nil {
		writeErr(w, http.StatusForbidden, "事件验证失败")
		return
	}
	if ev.Type == "url_verification" {
		writeJSON(w, http.StatusOK, map[string]string{"challenge": ev.Challenge})
		return
	}
	// deleted_v3 表示离职。人员更新、权限范围变动、单查无权限或查无此人都不表示离职。
	if ev.Header.Type == "contact.user.deleted_v3" {
		openID := ev.Event.Object.OpenID
		ms, err := strconv.ParseInt(ev.Header.Created, 10, 64)
		if err != nil || ms < now.Add(-24*time.Hour).UnixMilli() || ms > now.Add(5*time.Minute).UnixMilli() ||
			!strings.HasPrefix(openID, "ou_") || len(openID) <= 3 || len(openID) > 128 || strings.ContainsAny(openID, " \r\n\t\x00") {
			writeErr(w, http.StatusBadRequest, "离职事件缺少有效的员工标识或时间")
			return
		}
		if err := s.offboardCasdoorEmployee(r.Context(), staff.FeishuAppID, openID, time.UnixMilli(ms)); err != nil {
			s.log.Warn("处理飞书离职事件失败，等待重试")
			writeErr(w, http.StatusServiceUnavailable, "离职处理暂时不可用")
			return
		}
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

func (s *Server) offboardCasdoorEmployee(ctx context.Context, appID, openID string, occurred time.Time) error {
	u, guard, err := s.store.CasdoorOffboardingTarget(ctx, appID, openID, occurred)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if u.Disabled {
		return nil
	}
	disabled := true
	err = s.store.UpdateUser(ctx, u.ID, store.UserPatch{Disabled: &disabled, CasdoorGuard: guard})
	if errors.Is(err, store.ErrNotFound) {
		// 受保护账号、过期事件或另一实例已处理，交由管理员核对，不强制重试。
		s.auditSystem(ctx, auditUserUpdate, u.Username, map[string]any{"reason": "casdoor_offboarding_skipped"})
		return nil
	}
	if err != nil {
		return err
	}
	s.auditSystem(ctx, auditUserUpdate, u.Username, map[string]any{"disabled": true, "reason": "casdoor_feishu_departure"})
	s.hub.notify()
	s.purgeUserCredentials(ctx, u.ID)
	return nil
}
