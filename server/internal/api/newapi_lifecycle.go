package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hikariming/dsh-ee/server/internal/newapi"
	"github.com/hikariming/dsh-ee/server/internal/secret"
	"github.com/hikariming/dsh-ee/server/internal/store"
)

type employeeManager interface {
	Provision(context.Context, int64, string, string) (int64, int64, string, error)
	Disable(context.Context, int64, int64, string) error
}

// The service identity is deployment-managed. Neither the provider editor nor
// the employees can change the target to which these credentials will be sent.
type NewAPILifecycle struct {
	providerID int64
	manager    newapi.Manager
}

func LoadNewAPILifecycle(path string) (*NewAPILifecycle, error) {
	if path == "" {
		return nil, nil
	}
	invalid := errors.New("New API 自动开通配置无效，请检查独立密钥文件、供应商 ID、地址和专用管理员信息")
	f, err := os.Open(path)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(raw) > 16384 || !utf8.Valid(raw) {
		return nil, invalid
	}
	var cfg struct {
		ProviderID    int64  `json:"provider_id"`
		BaseURL       string `json:"base_url"`
		AdminID       int64  `json:"admin_user_id"`
		AdminToken    string `json:"admin_access_token"`
		AdminPassword string `json:"admin_password"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, invalid
	}
	base := strings.TrimSuffix(cfg.BaseURL, "/")
	if cfg.ProviderID <= 0 || cfg.AdminID <= 0 || newapi.ValidateBaseURL(base) != nil ||
		!newapi.ValidAccessToken(cfg.AdminToken) || strings.TrimSpace(cfg.AdminPassword) == "" || utf8.RuneCountInString(cfg.AdminPassword) > 128 {
		return nil, invalid
	}
	u, _ := url.Parse(base)
	if u.Scheme == "http" {
		addr, err := netip.ParseAddr(u.Hostname())
		if err != nil || !addr.IsLoopback() {
			return nil, invalid
		}
	}
	return &NewAPILifecycle{providerID: cfg.ProviderID, manager: newapi.Manager{BaseURL: base, AdminID: cfg.AdminID, AdminToken: cfg.AdminToken, AdminPassword: cfg.AdminPassword}}, nil
}

func (s *Server) sealNewAPIBinding(pid, uid, remote, token int64, base, key string) (*store.NewAPIBinding, error) {
	raw, err := json.Marshal(employeeCredential{ProviderID: pid, UserID: uid, NewAPIUserID: remote, TokenID: token, BaseURL: base, Key: key})
	if err != nil {
		return nil, err
	}
	enc, err := s.box.Seal(raw)
	if err != nil {
		return nil, err
	}
	return &store.NewAPIBinding{ProviderID: pid, UserID: uid, NewAPIUserID: remote, TokenID: token, Username: strconv.FormatInt(uid, 10), BaseURL: base, KeyEnc: enc}, nil
}

func (s *Server) scheduleNewAPI(ctx context.Context, u *store.User) {
	cfg := s.opts.NewAPI
	if cfg == nil || s.opts.DemoSite != nil || u.Disabled || u.AccountType != store.AccountHuman {
		return
	}
	// A generated password is used only by this service for its own synthetic account.
	// It is not derived from a user's password, nor from any public identifier.
	marker := "ee" + secret.Hash(secret.Token())[:18]
	raw := marker + secret.Token()
	enc, err := s.box.Seal([]byte(raw))
	if err == nil {
		var queued bool
		queued, err = s.store.EnqueueNewAPIProvision(ctx, store.NewAPIJob{ProviderID: cfg.providerID, UserID: u.ID, BaseURL: cfg.manager.BaseURL, Marker: marker, PasswordEnc: enc})
		if queued {
			select {
			case s.newAPIKick <- struct{}{}:
			default:
			}
		}
	}
	if err != nil {
		s.log.Error("New API 开通任务写入失败，下次登录重试", "employee", u.ID)
	}
}

// One in-flight HTTP operation per worker. Claims are database-backed across
// replicas. Disabled accounts always take precedence over new enrollments.
func (s *Server) RunNewAPILifecycle(ctx context.Context) {
	cfg := s.opts.NewAPI
	if cfg == nil || s.opts.DemoSite != nil {
		return
	}
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		j, err := s.store.ClaimNewAPIJob(ctx, cfg.providerID, cfg.manager.BaseURL)
		if err == nil && j != nil {
			s.processNewAPIJob(ctx, j, &cfg.manager)
			continue
		}
		if err != nil && ctx.Err() == nil {
			s.log.Error("New API 待办任务读取失败")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.newAPIKick:
		}
	}
}

func (s *Server) applyNewAPIJob(ctx context.Context, j *store.NewAPIJob, m employeeManager) error {
	if j.State == store.NewAPIDisable {
		return m.Disable(ctx, j.UserID, j.RemoteID, j.Marker)
	}
	raw, err := s.box.Open(j.PasswordEnc)
	if err != nil || !strings.HasPrefix(string(raw), j.Marker) {
		return store.ErrConflict
	}
	remote, token, key, err := m.Provision(ctx, j.UserID, j.Marker, string(raw[len(j.Marker):]))
	if err != nil {
		return err
	}
	b, err := s.sealNewAPIBinding(j.ProviderID, j.UserID, remote, token, j.BaseURL, key)
	if err != nil {
		return err
	}
	return s.store.CompleteNewAPIProvision(ctx, j, b)
}

func newAPIJobError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, newapi.ErrManagerAuth):
		return "manager_auth"
	case errors.Is(err, newapi.ErrManagedIdentity):
		return "identity"
	case errors.Is(err, newapi.ErrManagedLogin):
		return "employee_login"
	case errors.Is(err, newapi.ErrManagedToken):
		return "token"
	case errors.Is(err, newapi.ErrDisableProof):
		return "verification"
	case errors.Is(err, newapi.ErrRateLimited):
		return "rate_limit"
	case errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrDuplicate):
		return "conflict"
	default:
		return "upstream"
	}
}

func (s *Server) processNewAPIJob(ctx context.Context, j *store.NewAPIJob, m employeeManager) {
	work, cancel := context.WithTimeout(ctx, 40*time.Second)
	err := s.applyNewAPIJob(work, j, m)
	cancel()
	reason := newAPIJobError(err)
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if err != nil || j.State == store.NewAPIDisable {
		delay := time.Second * 15 << min(j.Attempts, 6)
		switch reason {
		case "rate_limit":
			delay = 20 * time.Minute
		case "verification", "manager_auth", "employee_login", "identity", "conflict":
			delay = time.Hour
		}
		if e := s.store.FinishNewAPIJob(finish, j, reason, delay); e != nil {
			if !errors.Is(e, store.ErrConflict) {
				s.log.Error("New API 任务结果写入失败", "employee", j.UserID)
			}
			return
		}
	}
	action := "provider.newapi.provision"
	if j.State == store.NewAPIDisable {
		action = "provider.newapi.disable"
		if reason == "" && j.NeedsDisableRecheck() {
			action += ".recheck"
		}
	}
	if reason != "" {
		action += ".retry"
		s.log.Warn("New API 任务待重试", "employee", j.UserID, "operation", j.State, "reason", reason)
	}
	if err := s.store.InsertAudit(finish, &store.AuditLog{ActorName: "system", Action: action, Target: strconv.FormatInt(j.UserID, 10), Detail: map[string]any{"provider_id": j.ProviderID, "reason": reason, "attempt": j.Attempts + 1}}); err != nil {
		s.log.Warn("New API 审计写入失败", "employee", j.UserID)
	}
}
