package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hikariming/dsh-ee/server/internal/newapi"
	"github.com/hikariming/dsh-ee/server/internal/store"
)

const newAPIProbeKeyMessage = "请填写 sk- 开头的模型探测密钥或留空，请勿使用面板访问令牌"

func validProbeKey(key string) bool {
	return key == "" || (strings.HasPrefix(key, "sk-") && len(key) > 3 && !strings.ContainsAny(key, " \t\r\n"))
}

var errNewAPIBindingRequired = errors.New("New API employee credential unavailable")
var errNewAPIProvisionPending = errors.New("New API employee credential pending")

// The binding is sealed together with its owner and destination. Moving encrypted
// blobs between rows must never change whose New API account bears the charge.
type employeeCredential struct {
	ProviderID, UserID, NewAPIUserID, TokenID int64
	BaseURL, Key                              string
}

func (s *Server) modelRequestKey(ctx context.Context, p *store.Provider, userID int64) ([]byte, error) {
	if p.Vendor != store.VendorNewAPI {
		return s.openProviderKey(p)
	}
	b, err := s.store.GetNewAPIBinding(ctx, p.ID, userID)
	if notFound(err) {
		if cfg := s.opts.NewAPI; cfg != nil && cfg.providerID == p.ID && cfg.manager.BaseURL == p.BaseURL {
			pending, err := s.store.NewAPIProvisionPending(ctx, p.ID, userID)
			if err != nil {
				return nil, err
			}
			if pending {
				return nil, errNewAPIProvisionPending
			}
		}
		return nil, errNewAPIBindingRequired
	}
	if err != nil {
		return nil, err
	}
	raw, err := s.box.Open(b.KeyEnc)
	if err != nil {
		return nil, err
	}
	var c employeeCredential
	if json.Unmarshal(raw, &c) != nil || c.Key == "" || c.UserID != userID || c.ProviderID != p.ID ||
		c.NewAPIUserID != b.NewAPIUserID || c.TokenID != b.TokenID || c.BaseURL != p.BaseURL ||
		b.BaseURL != p.BaseURL || b.Username != strconv.FormatInt(userID, 10) {
		return nil, errNewAPIBindingRequired
	}
	return []byte(c.Key), nil
}

// Keep loopback / LAN requests off environment-configured proxies. Do not
// forward a bearer credential on redirect, even to another path on this host.
var newAPIInference = &http.Client{
	Transport:     &http.Transport{ResponseHeaderTimeout: 2 * time.Minute, IdleConnTimeout: 90 * time.Second, MaxIdleConnsPerHost: 32},
	CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("New API redirect refused") },
}

func (s *Server) doModelRequest(p *store.Provider, req *http.Request) (*http.Response, error) {
	if p.Vendor != store.VendorNewAPI {
		return s.upstream.Do(req)
	}
	if s.opts.DemoSite != nil || newapi.ValidateBaseURL(p.BaseURL) != nil {
		return nil, errors.New("New API endpoint unavailable")
	}
	return newAPIInference.Do(req)
}

func (s *Server) newAPIProvider(w http.ResponseWriter, r *http.Request) *store.Provider {
	id, ok := pathID(w, r)
	if !ok {
		return nil
	}
	p, err := s.store.GetProvider(r.Context(), id)
	if notFound(err) || (err == nil && p.Vendor != store.VendorNewAPI) {
		writeErr(w, http.StatusNotFound, "New API 供应商不存在")
		return nil
	}
	if err != nil {
		s.internalErr(w, r, err)
		return nil
	}
	return p
}

func (s *Server) handleNewAPIBindings(w http.ResponseWriter, r *http.Request) {
	p := s.newAPIProvider(w, r)
	if p == nil {
		return
	}
	bindings, err := s.store.ListNewAPIBindings(r.Context(), p.ID)
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	// ProvidersManage does not grant access to the complete personnel record.
	choices := make([]map[string]any, 0, len(users))
	for _, u := range users {
		if u.AccountType == store.AccountHuman {
			choices = append(choices, map[string]any{"id": u.ID, "username": u.Username, "display_name": u.DisplayName, "disabled": u.Disabled})
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	jobs, err := s.store.ListNewAPIJobs(r.Context(), p.ID)
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	cfg := s.opts.NewAPI
	writeJSON(w, http.StatusOK, map[string]any{"bindings": nonNil(bindings), "users": choices, "lifecycle": jobs, "automatic": cfg != nil && cfg.providerID == p.ID && cfg.manager.BaseURL == p.BaseURL && s.opts.DemoSite == nil})
}

func newAPIEmployeeID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("userID"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "员工 ID 无效")
		return 0, false
	}
	return id, true
}

func (s *Server) handlePutNewAPIBinding(w http.ResponseWriter, r *http.Request) {
	p := s.newAPIProvider(w, r)
	if p == nil {
		return
	}
	uid, ok := newAPIEmployeeID(w, r)
	if !ok {
		return
	}
	var input struct {
		UserID      int64  `json:"new_api_user_id"`
		TokenID     int64  `json:"token_id"`
		AccessToken string `json:"access_token"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	u, err := s.store.GetUser(r.Context(), uid)
	if notFound(err) || (err == nil && (u.Disabled || u.AccountType != store.AccountHuman)) {
		writeErr(w, http.StatusBadRequest, "请选择已启用的员工")
		return
	}
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	// ResolveEmployeeKey authenticates the owner of this particular token. The input
	// dashboard access token is never persisted, returned or recorded in audit.
	key, displayName, err := newapi.ResolveEmployeeKey(r.Context(), p.BaseURL, uid, input.UserID, input.TokenID, strings.TrimSpace(input.AccessToken))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := s.sealNewAPIBinding(p.ID, uid, input.UserID, input.TokenID, p.BaseURL, key)
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	b.VerifiedDisplayName = &displayName
	err = s.store.PutNewAPIBinding(r.Context(), b)
	if errors.Is(err, store.ErrDuplicate) || errors.Is(err, store.ErrConflict) || notFound(err) {
		writeErr(w, http.StatusConflict, "绑定冲突或账号状态已变化，请刷新并核对员工和令牌归属")
		return
	}
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	s.audit(r, "provider.newapi.bind", b.Username, map[string]any{"provider_id": p.ID, "user_id": uid, "new_api_user_id": b.NewAPIUserID, "token_id": b.TokenID})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteNewAPIBinding(w http.ResponseWriter, r *http.Request) {
	p := s.newAPIProvider(w, r)
	if p == nil {
		return
	}
	uid, ok := newAPIEmployeeID(w, r)
	if !ok {
		return
	}
	err := s.store.DeleteNewAPIBinding(r.Context(), p.ID, uid)
	if notFound(err) {
		writeErr(w, http.StatusNotFound, "未找到该员工的 New API 绑定")
		return
	}
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	s.audit(r, "provider.newapi.unbind", strconv.FormatInt(uid, 10), map[string]any{"provider_id": p.ID, "user_id": uid})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
