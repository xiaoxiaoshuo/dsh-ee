package api_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/hikariming/dsh-ee/server/internal/api"
	"github.com/hikariming/dsh-ee/server/internal/rbac"
	"github.com/hikariming/dsh-ee/server/internal/secret"
	"github.com/hikariming/dsh-ee/server/internal/store"
)

func TestCasdoorFeishuOffboarding(t *testing.T) {
	ctx := t.Context()
	const appID, tenant, token, key = "cli_staff", "staff-org", "staff-verification", "staff-encryption"
	staff := &api.CasdoorStaff{
		Organization: "staff", Issuer: "https://sso.example.org", ClientID: "employee", FeishuAppID: appID,
		FeishuOffboarding: &api.FeishuOffboarding{TenantKey: tenant, VerificationToken: token, EncryptKey: key},
	}
	f := newPrincipalFixtureWith(t, func(opts *api.Options) { opts.Casdoor = staff })
	st := f.st
	employee := func(name, app, open string) *store.User {
		t.Helper()
		u, created, err := st.ProvisionCasdoor(ctx, store.CasdoorIdentity{
			Issuer: staff.Issuer, Subject: name, FeishuAppID: app, FeishuOpenID: open, DisplayName: name,
		}, true)
		if err != nil || !created {
			t.Fatalf("provision: %v", err)
		}
		return u
	}
	u := employee("employee", appID, "ou_employee")
	other := employee("other", "other-app", "ou_employee")
	admin := employee("manager", appID, "ou_manager")
	super, err := st.GetRoleByCode(ctx, rbac.RoleSuper)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserRoles(ctx, admin.ID, []int64{super.ID}); err != nil {
		t.Fatal(err)
	}
	provider := &store.Provider{Name: "upstream", Vendor: store.VendorNewAPI, BaseURL: "https://example.invalid", APIKeyEnc: []byte{1}, Enabled: true}
	if err := st.CreateProvider(ctx, provider); err != nil {
		t.Fatal(err)
	}
	job := store.NewAPIJob{ProviderID: provider.ID, UserID: u.ID, BaseURL: provider.BaseURL, Marker: "01234567890123456789", PasswordEnc: []byte{1}}
	if ok, err := st.EnqueueNewAPIProvision(ctx, job); !ok || err != nil {
		t.Fatalf("provision job: %v", err)
	}
	lease, err := st.ClaimNewAPIJob(ctx, provider.ID, provider.BaseURL)
	if err != nil || lease == nil {
		t.Fatalf("claim job: %v", err)
	}
	if err := st.CompleteNewAPIProvision(ctx, lease, &store.NewAPIBinding{
		ProviderID: provider.ID, UserID: u.ID, NewAPIUserID: 567, TokenID: 123, BaseURL: provider.BaseURL, KeyEnc: []byte{2},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, secret.Hash("session"), u.ID, time.Hour); err != nil {
		t.Fatal(err)
	}
	access := &store.AccessToken{UserID: u.ID, Name: "staff", Source: "device", ClientKind: store.ClientKindDSH, CreatedBy: u.ID}
	refresh := &store.RefreshToken{FamilyID: store.NewRefreshFamilyID(), SecretHash: secret.Hash("refresh"),
		ExpiresAt: time.Now().Add(time.Hour), FamilyExpiresAt: time.Now().Add(2 * time.Hour)}
	if err := st.CreateAccessTokenWithRefresh(ctx, access, secret.Hash("access"), refresh); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateAPIKey(ctx, &store.APIKey{UserID: u.ID, CreatedBy: u.ID, Name: "staff"}, secret.Hash("key")); err != nil {
		t.Fatal(err)
	}
	post := func(body []byte, headers map[string]string, want int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.ts.URL+"/api/auth/casdoor/feishu/events", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := f.ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		got, _ := io.ReadAll(resp.Body)
		expect(t, "offboarding webhook", resp.StatusCode, want, got)
		return got
	}
	sign := func(body []byte, at time.Time) map[string]string {
		timestamp := strconv.FormatInt(at.Unix(), 10)
		sum := sha256.Sum256(append([]byte(timestamp+"nonce-1"+key), body...))
		return map[string]string{"X-Lark-Request-Timestamp": timestamp, "X-Lark-Request-Nonce": "nonce-1", "X-Lark-Signature": hex.EncodeToString(sum[:])}
	}
	challenge, _ := feishuEncrypt(t, key, map[string]string{"type": "url_verification", "token": token, "challenge": "challenge-1"})
	if !bytes.Contains(post(challenge, nil, 200), []byte("challenge-1")) {
		t.Fatal("missing challenge")
	}
	invalidChallenge, _ := feishuEncrypt(t, key, map[string]string{"type": "url_verification", "token": "different", "challenge": "challenge-2"})
	post(invalidChallenge, nil, 403)
	now := time.Now()
	event := func(kind, open string, fields map[string]string) []byte {
		header := map[string]string{"event_id": secret.Token(), "token": token, "app_id": appID, "tenant_key": tenant,
			"create_time": strconv.FormatInt(now.UnixMilli(), 10), "event_type": kind}
		for k, v := range fields {
			header[k] = v
		}
		body, _ := feishuEncrypt(t, key, map[string]any{
			"schema": "2.0", "header": header, "event": map[string]any{"object": map[string]string{"open_id": open}},
		})
		return body
	}
	const left = "contact.user.deleted_v3"
	body := event(left, "ou_employee", nil)
	post(body, nil, 403)
	post(body, sign(body, now.Add(-10*time.Minute)), 403)
	post(body, sign(challenge, now), 403)
	post([]byte(`{"schema":"2.0"}`), sign([]byte(`{"schema":"2.0"}`), now), 403)
	for _, fields := range []map[string]string{{"app_id": "wrong"}, {"tenant_key": "wrong"}, {"token": "wrong"}, {"event_id": ""}} {
		b := event(left, "ou_employee", fields)
		post(b, sign(b, now), 403)
	}
	bad := event(left, "", nil)
	post(bad, sign(bad, now), 400)
	old := event(left, "ou_employee", map[string]string{"create_time": strconv.FormatInt(now.Add(-25*time.Hour).UnixMilli(), 10)})
	post(old, sign(old, now), 400)
	for _, b := range [][]byte{
		event("contact.user.updated_v3", "ou_employee", nil), event("contact.scope.updated_v3", "ou_employee", nil),
		event(left, "ou_missing", nil), event(left, "ou_manager", nil),
		event(left, "ou_employee", map[string]string{"create_time": strconv.FormatInt(now.Add(-time.Hour).UnixMilli(), 10)}),
	} {
		post(b, sign(b, now), 200)
	}
	assertDisabled := func(id int64, disabled bool) {
		t.Helper()
		if got, err := st.GetUser(ctx, id); err != nil || got.Disabled != disabled {
			t.Fatalf("user %d want disabled=%v: %v", id, disabled, err)
		}
	}
	assertDisabled(u.ID, false)
	assertDisabled(admin.ID, false)
	// 事件生成至实际投递之间发生普通资料保存、额度变化和登录，仍应处理离职。
	language, disabled, quota := "en", false, int64(731)
	if err := st.UpdateUser(ctx, u.ID, store.UserPatch{Language: &language, Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserQuota(ctx, u.ID, store.UserQuotaPatch{MonthlyTokenLimit: &quota}); err != nil {
		t.Fatal(err)
	}
	if err := st.TouchLogin(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	post(body, sign(body, now), 200)
	post(body, sign(body, now), 200)
	assertDisabled(u.ID, true)
	assertDisabled(other.ID, false)
	if _, err := st.GetNewAPIBinding(ctx, provider.ID, u.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("binding not cleared: %v", err)
	}
	out, err := st.ClaimNewAPIJob(ctx, provider.ID, provider.BaseURL)
	if err != nil || out == nil || out.State != store.NewAPIDisable || out.RemoteID != 567 || out.UserID != u.ID {
		t.Fatalf("missing remote disable: %v", err)
	}
	// 手工重新启用后，旧会话和密钥仍不可用，旧事件的重放不能再次停用账号。
	if err := st.UpdateUser(ctx, u.ID, store.UserPatch{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	post(body, sign(body, now), 200)
	assertDisabled(u.ID, false)
	if _, err := st.SessionUser(ctx, secret.Hash("session")); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("prior session still usable: %v", err)
	}
	if _, err := st.ActiveAccessToken(ctx, secret.Hash("access")); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("prior access token still usable: %v", err)
	}
	if _, err := st.RotateRefreshToken(ctx, store.RefreshGrant{OldHash: secret.Hash("refresh"), DeclaredClientKind: store.ClientKindDSH}); !errors.Is(err, store.ErrRefreshInvalid) {
		t.Fatalf("prior refresh token still usable: %v", err)
	}
	if _, _, err := st.ActiveKeyByHash(ctx, secret.Hash("key")); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("prior API key still usable: %v", err)
	}
}
