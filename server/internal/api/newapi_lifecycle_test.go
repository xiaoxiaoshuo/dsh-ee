package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hikariming/dsh-ee/server/internal/api"
	"github.com/hikariming/dsh-ee/server/internal/rbac"
	"github.com/hikariming/dsh-ee/server/internal/store"
)

func managerFile(t *testing.T, base string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"provider_id": 2, "base_url": base, "admin_user_id": 12, "admin_access_token": "nap_test_only", "admin_password": "test-step-up"})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func loadManager(t *testing.T, data string) (*api.NewAPILifecycle, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "manager.json")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return api.LoadNewAPILifecycle(path)
}

func TestNewAPILifecycleConfig(t *testing.T) {
	if cfg, err := api.LoadNewAPILifecycle(""); cfg != nil || err != nil {
		t.Fatal("must be opt-in")
	}
	good := managerFile(t, "https://example.org/employee/v1")
	for _, raw := range []string{good, managerFile(t, "http://127.0.0.1:3000/v1/")} {
		if cfg, err := loadManager(t, raw); err != nil || cfg == nil {
			t.Fatalf("valid config rejected: %v", err)
		}
	}
	for _, raw := range []string{
		managerFile(t, "http://10.0.0.1:3000/v1"), managerFile(t, "https://admin@example.org/v1"), managerFile(t, "https://example.org/api"),
		strings.Replace(good, "nap_test_only", "nap_invalid!", 1), strings.Replace(good, "test-step-up", "", 1),
		strings.Replace(good, "admin_user_id", "admin", 1), good + "{}", good + strings.Repeat(" ", 16384),
	} {
		cfg, err := loadManager(t, raw)
		if cfg != nil || err == nil || strings.Contains(err.Error(), "test-step-up") || strings.Contains(err.Error(), "nap_") {
			t.Fatal("unsafe configuration was accepted or reflected")
		}
	}
}

func TestNewAPIFirstLoginAndRateLimit(t *testing.T) {
	var count atomic.Int32
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/user/self" || r.Header.Get("New-Api-User") != "12" {
			t.Error("unexpected upstream request")
		}
		count.Add(1)
		http.Error(w, "sensitive upstream detail", 429)
	}))
	defer panel.Close()
	base := panel.URL + "/v1"
	cfg, err := loadManager(t, managerFile(t, base))
	if err != nil {
		t.Fatal(err)
	}
	f := newPrincipalFixtureWith(t, func(o *api.Options) { o.NewAPI = cfg })
	code, body := f.admin.do("POST", "/api/admin/providers", map[string]any{"vendor": "newapi", "name": "employee-pilot", "base_url": base, "models": []string{"chat"}, "enabled": true}, nil)
	expect(t, "provider", code, 201, body)
	p := decode[store.Provider](t, body)
	if p.ID != 2 || !p.Enabled {
		t.Fatal("fixture provider mismatch")
	}
	u := f.user(t, "employee-auto", nil)
	login := func(username, password string, want int) {
		t.Helper()
		code, body := newClient(t, f.ts.URL).do("POST", "/api/auth/login", map[string]string{"username": username, "password": password}, nil)
		expect(t, "login", code, want, body)
	}
	jobs := func() []store.NewAPIJob {
		t.Helper()
		code, body := f.admin.do("GET", "/api/admin/providers/"+itoa(p.ID)+"/newapi-bindings", nil, nil)
		expect(t, "list lifecycle", code, 200, body)
		for _, bad := range []string{"nap_", "test-step-up", "sensitive upstream detail", "ownership_marker", "password_enc", "lease_id", panel.URL} {
			if strings.Contains(string(body), bad) {
				t.Fatalf("exposed field %s", bad)
			}
		}
		view := decode[struct {
			Automatic bool              `json:"automatic"`
			Lifecycle []store.NewAPIJob `json:"lifecycle"`
		}](t, body)
		if !view.Automatic {
			t.Fatal("provider automation not visible")
		}
		return view.Lifecycle
	}
	login("admin", "admin-password-123", 200)
	login(u.Username, "incorrect", 401)
	if len(jobs()) != 0 {
		t.Fatal("superuser or failed login queued")
	}
	for range 2 {
		login(u.Username, "employee-password-1", 200)
	}
	if j := jobs(); len(j) != 1 || j[0].UserID != u.ID || j[0].State != store.NewAPIProvision || count.Load() != 0 {
		t.Fatal("issuance must be asynchronous and idempotent")
	}
	f.token(t, u.ID, "ee_at_jit", []string{rbac.ScopeModels}, nil, nil)
	code, body = newClient(t, f.ts.URL).do("POST", "/v1/chat/completions", map[string]any{"model": "chat", "messages": []any{map[string]string{"role": "user", "content": "test"}}, "max_tokens": 12}, bearer("ee_at_jit"))
	if code != 503 || !strings.Contains(string(body), "newapi_provisioning") {
		t.Fatalf("must report pending without shared fallback: %d %s", code, body)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); f.srv.RunNewAPILifecycle(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		j := jobs()
		if len(j) == 1 && j[0].LastError == "rate_limit" && j[0].Attempts == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("missing retry state")
		}
		time.Sleep(30 * time.Millisecond)
	}
	login(u.Username, "employee-password-1", 200)
	if j := jobs(); len(j) != 1 || j[0].Attempts != 1 || count.Load() != 1 {
		t.Fatal("login reset retry backoff")
	}
}
