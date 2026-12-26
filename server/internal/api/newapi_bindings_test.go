package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hikariming/dsh-ee/server/internal/rbac"
	"github.com/hikariming/dsh-ee/server/internal/store"
)

// Both the ordinary fixture and the New API provider publish "chat". A fallback
// to the old shared provider would return 200, hiding a missing employee key.
func TestNewAPIEmployeeGateway(t *testing.T) {
	f := newPrincipalFixture(t)
	a := f.user(t, "newapi-alice", nil)
	b := f.user(t, "newapi-bob", nil)
	f.token(t, a.ID, "ee_at_alice", []string{rbac.ScopeModels}, nil, nil)
	f.token(t, b.ID, "ee_at_bob", []string{rbac.ScopeModels}, nil, nil)
	var calls atomic.Int32
	var down atomic.Bool
	probe := "sk-probe"
	key := func(id int64) string { return "sk-" + strings.Repeat("K", 43) + itoa(id) }
	pat := func(id int64) string { return "nap_" + strings.Repeat("P", 40) + itoa(id) }
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		respond := func(data any) { _ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data}) }
		switch r.URL.Path {
		case "/v1/models":
			if auth != "Bearer "+probe {
				t.Error("wrong discovery credential")
			}
			io.WriteString(w, `{"data":[{"id":"chat"}]}`)
			return
		case "/v1/chat/completions":
			calls.Add(1)
			if down.Load() {
				w.WriteHeader(503)
				io.WriteString(w, `{"error":{"message":"offline"}}`)
				return
			}
			var data struct {
				Model  string
				Stream bool
			}
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil || data.Model != "chat" {
				t.Error("invalid chat payload")
			}
			var marker string
			switch auth {
			case "Bearer " + key(101):
				marker = "alice"
			case "Bearer " + key(102):
				marker = "bob"
			case "Bearer " + key(103):
				marker = "rotated"
			default:
				t.Error("used a non-employee key")
				w.WriteHeader(401)
				return
			}
			if r.Header.Get("New-Api-User") != "" {
				t.Error("forwarded client identity header")
			}
			if data.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: {\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":1,\"total_tokens\":3}}\n\ndata: [DONE]\n\n", marker)
				return
			}
			fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`, marker)
			return
		}
		userID, _ := strconv.ParseInt(r.Header.Get("New-Api-User"), 10, 64)
		if auth != "Bearer "+pat(userID) {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.URL.Path == "/api/user/self":
			respond(map[string]any{"id": userID, "username": itoa(userID - 1000), "role": 1, "status": 1})
		case strings.HasPrefix(r.URL.Path, "/api/token/"):
			tk, _ := strconv.ParseInt(strings.Split(r.URL.Path, "/")[3], 10, 64)
			if strings.HasSuffix(r.URL.Path, "/key") {
				respond(map[string]any{"key": strings.TrimPrefix(key(tk), "sk-")})
				return
			}
			owner := a.ID + 1000
			if tk == 102 {
				owner = b.ID + 1000
			}
			respond(map[string]any{"id": tk, "user_id": owner, "status": 1, "expired_time": -1})
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	status, body := f.admin.do("POST", "/api/admin/providers", map[string]any{
		"name": "New API", "vendor": "newapi", "base_url": upstream.URL + "/v1", "models": []string{"chat"}, "priority": 500,
	}, nil)
	expect(t, "create without discovery key", status, 201, body)
	p := decode[store.Provider](t, body)
	root := "/api/admin/providers/" + itoa(p.ID)
	bindings := root + "/newapi-bindings"
	if p.Enabled {
		t.Fatal("new provider must not take over active models before explicitly enabled")
	}
	if p.APIKeyHint != "" {
		t.Fatal("empty probe key should have no hint")
	}
	for _, patch := range []map[string]any{{"vendor": "custom"}, {"base_url": upstream.URL + "/other/v1"}, {"api_key": "nap_private"}} {
		status, body = f.admin.do("PATCH", root, patch, nil)
		expect(t, "keep binding destination immutable", status, 400, body)
	}
	status, body = f.admin.do("PATCH", root, map[string]any{"api_key": probe}, nil)
	expect(t, "add probe key", status, 200, body)
	status, body = f.admin.do("POST", root+"/check", nil, nil)
	expect(t, "model discovery", status, 200, body)
	if !strings.Contains(string(body), `"chat"`) {
		t.Fatal("missing catalog")
	}

	c := newClient(t, f.ts.URL)
	status, body = c.do("POST", "/api/auth/login", map[string]string{"username": a.Username, "password": "employee-password-1"}, nil)
	expect(t, "employee login", status, 200, body)
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		path := bindings
		if method != "GET" {
			path += "/" + itoa(a.ID)
		}
		status, body = c.do(method, path, nil, nil)
		expect(t, "employee cannot manage credentials", status, 403, body)
	}
	call := func(who string, stream bool, want int, marker string) {
		h := bearer("ee_at_" + who)
		h["New-Api-User"] = "999"
		code, raw := c.do("POST", "/v1/chat/completions", map[string]any{"messages": []any{map[string]string{"role": "user", "content": "hello"}}, "model": "chat", "stream": stream, "user_id": 999, "max_tokens": 12}, h)
		if code != want || !strings.Contains(string(raw), marker) || strings.Contains(string(raw), "sk-") {
			t.Errorf("%s: expected %d / %s, got %d", who, want, marker, code)
		}
	}
	bind := func(uid, remote, tk int64, want int) {
		code, raw := f.admin.do("PUT", bindings+"/"+itoa(uid), map[string]any{"new_api_user_id": remote, "token_id": tk, "access_token": pat(remote)}, nil)
		expect(t, "bind employee", code, want, raw)
		if strings.Contains(string(raw), "nap_") || strings.Contains(string(raw), "sk-") {
			t.Fatal("leaked credentials")
		}
	}
	status, body = f.admin.do("PATCH", root, map[string]any{"enabled": true}, nil)
	expect(t, "activate employee routing", status, 200, body)
	call("alice", false, 403, "newapi_binding_required")
	bind(a.ID, b.ID+1000, 102, 400)
	bind(a.ID, a.ID+1000, 102, 400)
	if calls.Load() != 0 {
		t.Fatal("forwarded an unbound employee request")
	}
	bind(a.ID, a.ID+1000, 101, 200)
	bind(b.ID, b.ID+1000, 102, 200)
	status, body = f.admin.do("GET", bindings, nil, nil)
	expect(t, "list bindings", status, 200, body)
	var listing struct {
		Bindings []store.NewAPIBinding
		Users    []store.User
	}
	if json.Unmarshal(body, &listing) != nil || len(listing.Bindings) != 2 || len(listing.Users) < 2 || strings.Contains(string(body), "nap_") || strings.Contains(string(body), "sk-") || strings.Contains(string(body), "key_enc") {
		t.Fatal("incomplete or unsafe bindings response")
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() { call("alice", false, 200, "alice") })
		wg.Go(func() { call("bob", true, 200, "bob") })
	}
	wg.Wait()
	for _, user := range []store.User{a, b} {
		n, err := f.st.MonthTokensByUser(context.Background(), user.ID)
		if err != nil || n != 9 {
			t.Errorf("incorrect usage for %d: %d, %v", user.ID, n, err)
		}
	}
	bind(a.ID, a.ID+1000, 103, 200)
	call("alice", true, 200, "rotated")
	down.Store(true)
	call("bob", false, 503, "")
	down.Store(false)
	status, body = f.admin.do("DELETE", bindings+"/"+itoa(a.ID), nil, nil)
	expect(t, "remove binding", status, 200, body)
	call("alice", false, 403, "newapi_binding_required")
	call("bob", false, 200, "bob")
	bind(a.ID, a.ID+1000, 101, 200)
	for _, disabled := range []bool{true, false} {
		status, body = f.admin.do("PATCH", "/api/admin/users/"+itoa(a.ID), map[string]any{"disabled": disabled}, nil)
		expect(t, "change employee status", status, 200, body)
		if disabled {
			call("alice", false, 401, "")
		}
	}
	// Re-enabling the employee cannot restore pre-departure access tokens.
	// Even a freshly issued EE token must wait for a new personal binding.
	call("alice", false, 401, "")
	f.token(t, a.ID, "ee_at_rehired", []string{rbac.ScopeModels}, nil, nil)
	call("rehired", false, 403, "newapi_binding_required")
	status, body = f.admin.do("PATCH", "/api/admin/users/"+itoa(b.ID)+"/quota", map[string]any{"monthly_token_limit": 0}, nil)
	expect(t, "remove allowance", status, 200, body)
	before := calls.Load()
	call("bob", false, 429, "monthly_quota_exceeded")
	if calls.Load() != before {
		t.Fatal("forwarded over-quota request")
	}
}
