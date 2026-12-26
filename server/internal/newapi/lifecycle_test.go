package newapi

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	managedMarker   = "ee0123456789abcdefgh"
	matchUser       = `{"id":37,"username":"123","display_name":"` + managedMarker + `","role":1,"status":1}`
	matchToken      = `{"id":456,"user_id":37,"name":"` + managedMarker + `","status":1,"expired_time":-1}`
	searchPath      = "GET /api/user/search?keyword=123&p=1&page_size=100"
	tokenPath       = "GET /api/token/?p=1&page_size=100"
	proofPath       = "GET /api/verify/methods?scope=admin.user.manage"
	detailPath      = "GET /api/user/37"
	loginPath       = "POST /api/user/login"
	employeeSession = `{"access_token":"fixture-session","token_type":"Bearer","session":{"sid":"this-login","current":true},"user":` + matchUser + `}`
)

var (
	generatedPassword = base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("a", 32)))
	adminStep         = panelStep{"GET /api/user/self", `{"id":7,"role":10,"status":1}`}
	loginPolicy       = panelStep{"GET /api/status", `{"turnstile_check":false,"password_login_enabled":true,"password_login_encryption_enabled":false}`}
	plainKey          = panelStep{"GET /api/user/login/encryption-key", `{"enabled":false}`}
	found             = panelStep{searchPath, pageResult(matchUser)}
	detailStep        = panelStep{detailPath, matchUser}
	loggedIn          = panelStep{loginPath, employeeSession}
	logoutStep        = panelStep{"DELETE /api/user/sessions/this-login", "null"}
	methodsStep       = panelStep{proofPath, `{"scope":"admin.user.manage","password_encryption_enabled":false,"methods":[{"method":"password","available":true}]}`}
	verified          = panelStep{"POST /api/verify", `{"proof_token":"one-use","scope":"admin.user.manage","method":"password","expires_at":4102444800}`}
	managed           = panelStep{"POST /api/user/manage", "null"}
)

type panelStep struct{ route, data string }

func pageResult(items ...string) string {
	return fmt.Sprintf(`{"page":1,"page_size":100,"total":%d,"items":[%s]}`, len(items), strings.Join(items, ","))
}

// Run a strict ordered transcript. Rejected inputs must stop immediately,
// including no attempts to log in to an unrelated employee's account.
func testManager(t *testing.T, steps ...panelStep) *Manager {
	t.Helper()
	var idx atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(idx.Add(1)) - 1
		if n >= len(steps) || r.Method+" "+r.URL.RequestURI() != strings.Replace(steps[n].route, " /api/", " /panel/api/", 1) {
			t.Errorf("unexpected request at step %d", n)
			w.WriteHeader(400)
			return
		}
		step := steps[n]
		auth, id, proof := "Bearer "+testPAT, "7", ""
		switch {
		case step.route == loginPath || step.route == loginPolicy.route || step.route == plainKey.route:
			auth, id = "", ""
		case strings.HasPrefix(r.URL.Path, "/panel/api/token/") || step.route == logoutStep.route:
			auth, id = "Bearer fixture-session", "37"
		case step.route == managed.route:
			proof = "one-use"
		}
		if r.Header.Get("Authorization") != auth || r.Header.Get("New-Api-User") != id || r.Header.Get("X-Security-Proof") != proof || r.Header.Get("Cookie") != "" {
			t.Errorf("credential boundary violation at step %d", n)
		}
		var want map[string]any
		switch step.route {
		case "POST /api/user/":
			want = map[string]any{"role": float64(1), "username": "123", "password": generatedPassword, "display_name": managedMarker}
		case loginPath:
			want = map[string]any{"username": "123", "password": generatedPassword}
		case "POST /api/token/":
			want = map[string]any{"name": managedMarker, "unlimited_quota": true, "allow_user_quota_query": false, "expired_time": float64(-1)}
		case "POST /api/verify":
			want = map[string]any{"method": "password", "password": "fixture-admin", "scope": "admin.user.manage", "context": map[string]any{"user_id": float64(37), "action": "disable"}}
		case managed.route:
			want = map[string]any{"id": float64(37), "action": "disable"}
		}
		if want != nil {
			var got map[string]any
			if json.NewDecoder(r.Body).Decode(&got) != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("unexpected payload at step %d", n)
			}
		}
		w.Header().Set("Set-Cookie", "mustnotpersist=test; Path=/")
		if step.data == "denied" {
			fmt.Fprintf(w, `{"success":false,"message":"%s %s %s"}`, testPAT, testKey, generatedPassword)
			return
		}
		if step.data == "limited" {
			w.WriteHeader(429)
			return
		}
		fmt.Fprintf(w, `{"success":true,"data":%s}`, step.data)
	}))
	t.Cleanup(func() {
		server.Close()
		if int(idx.Load()) != len(steps) {
			t.Errorf("got %d calls, expected %d", idx.Load(), len(steps))
		}
	})
	return &Manager{BaseURL: server.URL + "/panel/v1/", AdminID: 7, AdminToken: testPAT, AdminPassword: "fixture-admin"}
}

func TestManagerProvisionAndRetry(t *testing.T) {
	firstPage := strings.Repeat(`{"id":123,"username":"1234"},`, 100)
	nonmatch := `{"page":1,"page_size":100,"total":101,"items":[` + strings.TrimSuffix(firstPage, ",") + `]}`
	second := `{"page":2,"page_size":100,"total":101,"items":[` + matchUser + `]}`
	token := panelStep{tokenPath, pageResult(matchToken)}
	reveal := panelStep{"POST /api/token/456/key", `{"key":"` + testKey + `"}`}
	m := testManager(t,
		adminStep, panelStep{searchPath, pageResult()}, loginPolicy, plainKey, panelStep{"POST /api/user/", "null"},
		found, detailStep, loggedIn, panelStep{tokenPath, pageResult()}, panelStep{"POST /api/token/", "null"}, token, reveal, logoutStep,
		adminStep, panelStep{searchPath, nonmatch}, panelStep{strings.Replace(searchPath, "p=1", "p=2", 1), second}, detailStep,
		loginPolicy, plainKey, loggedIn, token, reveal, logoutStep)
	for range 2 {
		uid, tid, key, err := m.Provision(t.Context(), 123, managedMarker, generatedPassword)
		if err != nil || uid != 37 || tid != 456 || key != "sk-"+testKey {
			t.Fatalf("unexpected provision result: %v", err)
		}
	}
}

func TestManagerRecoversInterruptedWrites(t *testing.T) {
	// The panel can commit a write even when an intermediary returns a
	// failure. Every subsequent attempt must start with the original marker.
	m := testManager(t,
		adminStep, panelStep{searchPath, pageResult()}, loginPolicy, plainKey, panelStep{"POST /api/user/", "denied"},
		adminStep, found, detailStep, loginPolicy, plainKey, loggedIn, panelStep{tokenPath, pageResult()}, panelStep{"POST /api/token/", "denied"}, logoutStep,
		adminStep, found, detailStep, loginPolicy, plainKey, loggedIn, panelStep{tokenPath, pageResult(matchToken)},
		panelStep{"POST /api/token/456/key", `{"key":"sk-` + testKey + `"}`}, logoutStep,
	)
	for _, want := range []error{errCreateManaged, ErrManagedToken} {
		uid, id, key, err := m.Provision(t.Context(), 123, managedMarker, generatedPassword)
		if !errors.Is(err, want) || uid != 0 || id != 0 || key != "" {
			t.Fatal("interrupted write returned credentials")
		}
	}
	uid, id, key, err := m.Provision(t.Context(), 123, managedMarker, generatedPassword)
	if err != nil || uid != 37 || id != 456 || key != "sk-"+testKey {
		t.Fatal("did not recover original managed account and token")
	}
}

func TestManagerProvisionRejects(t *testing.T) {
	valid := []panelStep{adminStep, found, detailStep, loginPolicy, plainKey, loggedIn}
	login := func(step panelStep) []panelStep { return append(valid[:5:5], step) }
	token := func(items ...string) []panelStep {
		return append(valid, panelStep{tokenPath, pageResult(items...)}, logoutStep)
	}
	for _, tc := range []struct {
		name  string
		steps []panelStep
		want  error
	}{
		{"root", []panelStep{{adminStep.route, `{"id":7,"role":100,"status":1}`}}, ErrManagerAuth},
		{"wrong PAT", []panelStep{{adminStep.route, `{"id":8,"role":10,"status":1}`}}, ErrManagerAuth},
		{"expired PAT", []panelStep{{adminStep.route, "denied"}}, ErrManagerAuth},
		{"rate limited", []panelStep{{adminStep.route, "limited"}}, ErrRateLimited},
		{"missing username", []panelStep{adminStep, {searchPath, pageResult(`{"id":37}`)}}, errResponse},
		{"malformed page", []panelStep{adminStep, {searchPath, `{"items":[],"total":1,"page":1,"page_size":100}`}}, errResponse},
		{"foreign marker", []panelStep{adminStep, {searchPath, pageResult(strings.Replace(matchUser, managedMarker, "not-ours", 1))}}, ErrManagedIdentity},
		{"duplicate employee", []panelStep{adminStep, {searchPath, pageResult(matchUser, matchUser)}}, ErrManagedIdentity},
		{"role changed", []panelStep{adminStep, found, {detailPath, strings.Replace(matchUser, `"role":1`, `"role":10`, 1)}}, ErrManagedIdentity},
		{"disabled", []panelStep{adminStep, found, {detailPath, strings.Replace(matchUser, `"status":1`, `"status":2`, 1)}}, ErrManagedIdentity},
		{"captcha", []panelStep{adminStep, {searchPath, pageResult()}, {loginPolicy.route, strings.Replace(loginPolicy.data, "false", "true", 1)}}, ErrManagedLogin},
		{"password login disabled", []panelStep{adminStep, found, detailStep, {loginPolicy.route, strings.Replace(loginPolicy.data, "true", "false", 1)}}, ErrManagedLogin},
		{"encryption mismatch", []panelStep{adminStep, found, detailStep, loginPolicy, {plainKey.route, `{"enabled":true}`}}, errEncryption},
		{"MFA challenge", login(panelStep{loginPath, `{"challenge_id":"verify"}`}), ErrManagedLogin},
		{"session mismatch", login(panelStep{loginPath, strings.Replace(employeeSession, managedMarker, "other", 1)}), ErrManagedIdentity},
		{"duplicate token", token(matchToken, matchToken), ErrManagedToken},
		{"expired token", token(strings.Replace(matchToken, "-1", "42", 1)), ErrManagedToken},
		{"disabled token", token(strings.Replace(matchToken, `"status":1`, `"status":2`, 1)), ErrManagedToken},
		{"foreign token", token(strings.Replace(matchToken, "37", "38", 1)), ErrManagedToken},
		{"masked key", append(valid, panelStep{tokenPath, pageResult(matchToken)}, panelStep{"POST /api/token/456/key", `{"key":"ab***cd"}`}, logoutStep), ErrManagedToken},
		{"ambiguous create", []panelStep{adminStep, {searchPath, pageResult()}, loginPolicy, plainKey, {"POST /api/user/", "denied"}}, errCreateManaged},
		{"ambiguous token", append(valid, panelStep{tokenPath, pageResult()}, panelStep{"POST /api/token/", "denied"}, logoutStep), ErrManagedToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := testManager(t, tc.steps...)
			uid, tk, key, err := m.Provision(t.Context(), 123, managedMarker, generatedPassword)
			if uid != 0 || tk != 0 || key != "" || !errors.Is(err, tc.want) {
				t.Fatal("unsafe or incorrect failure")
			}
		})
	}
}

func TestManagerDisable(t *testing.T) {
	disabled := panelStep{detailPath, strings.Replace(matchUser, `"status":1`, `"status":2`, 1)}
	changed := panelStep{detailPath, strings.Replace(matchUser, managedMarker, "foreign", 1)}
	for _, tc := range []struct {
		name   string
		remote int64
		steps  []panelStep
		want   error
	}{
		{"known", 37, []panelStep{adminStep, detailStep, methodsStep, plainKey, verified, detailStep, managed, disabled}, nil},
		{"recover", 0, []panelStep{adminStep, found, detailStep, methodsStep, plainKey, verified, detailStep, managed, disabled}, nil},
		{"already disabled", 37, []panelStep{adminStep, disabled}, nil},
		{"not created", 0, []panelStep{adminStep, {searchPath, pageResult()}}, nil},
		{"foreign employee", 0, []panelStep{adminStep, {searchPath, pageResult(changed.data)}}, ErrManagedIdentity},
		{"wrong ID", 37, []panelStep{adminStep, {detailPath, strings.Replace(matchUser, "37", "38", 1)}}, ErrManagedIdentity},
		{"renamed", 37, []panelStep{adminStep, {detailPath, strings.Replace(matchUser, "123", "321", 1)}}, ErrManagedIdentity},
		{"MFA", 37, []panelStep{adminStep, detailStep, {proofPath, strings.Replace(methodsStep.data, `"password"`, `"2fa"`, 1)}}, ErrDisableProof},
		{"wrong password", 37, []panelStep{adminStep, detailStep, methodsStep, plainKey, {verified.route, "denied"}}, ErrDisableProof},
		{"expired proof", 37, []panelStep{adminStep, detailStep, methodsStep, plainKey, {verified.route, strings.Replace(verified.data, "4102444800", "1", 1)}}, ErrDisableProof},
		{"wrong scope", 37, []panelStep{adminStep, detailStep, methodsStep, plainKey, {verified.route, strings.Replace(verified.data, "manage", "update", 1)}}, ErrDisableProof},
		{"changed after proof", 37, []panelStep{adminStep, detailStep, methodsStep, plainKey, verified, changed}, ErrManagedIdentity},
		{"unchanged after manage", 37, []panelStep{adminStep, detailStep, methodsStep, plainKey, verified, detailStep, managed, detailStep}, errDisableManaged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := testManager(t, tc.steps...)
			if err := m.Disable(t.Context(), 123, tc.remote, managedMarker); !errors.Is(err, tc.want) {
				t.Fatalf("unexpected disable result: %v", err)
			}
		})
	}
}

func TestManagerTransport(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("cross-origin request") }))
	defer other.Close()
	for _, status := range []int{200, 307, 502} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if status == 307 {
					http.Redirect(w, r, other.URL, status)
					return
				}
				w.WriteHeader(status)
				_, _ = io.WriteString(w, strings.Repeat(testPAT, maxResponse/len(testPAT)+1))
			}))
			defer server.Close()
			m := &Manager{BaseURL: server.URL + "/v1", AdminID: 7, AdminToken: testPAT}
			if err := m.Disable(t.Context(), 123, 37, managedMarker); err == nil || strings.Contains(err.Error(), testPAT) || strings.Contains(err.Error(), server.URL) {
				t.Fatal("unsafe upstream error")
			}
		})
	}
	m := testManager(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(m.Disable(ctx, 123, 37, managedMarker), errPanelRequest) {
		t.Fatal("cancellation")
	}
	if !errors.Is(m.Disable(t.Context(), 123, -1, managedMarker), ErrManagedIdentity) {
		t.Fatal("negative remote ID")
	}
	if !errors.Is(m.Disable(t.Context(), 123, 37, ""), ErrManagedIdentity) {
		t.Fatal("invalid marker")
	}
	if _, _, _, err := m.Provision(t.Context(), 123, managedMarker, ""); !errors.Is(err, ErrManagedIdentity) {
		t.Fatal("missing managed password")
	}
	if _, _, _, err := m.Provision(t.Context(), 123, managedMarker, strings.Repeat("*", 43)); !errors.Is(err, ErrManagedIdentity) {
		t.Fatal("malformed managed password")
	}
	if _, _, _, err := m.Provision(t.Context(), 0, managedMarker, generatedPassword); !errors.Is(err, ErrManagedIdentity) {
		t.Fatal("invalid employee ID")
	}
	m.AdminToken = "sk-not-a-panel-token"
	if !errors.Is(m.Disable(t.Context(), 123, 37, managedMarker), ErrManagerAuth) {
		t.Fatal("invalid manager token")
	}
	m.AdminToken = testPAT
	m.BaseURL = "https://user@example.com/v1"
	if !errors.Is(m.Disable(t.Context(), 123, 37, managedMarker), errBase) {
		t.Fatal("invalid base")
	}
}

func TestManagerEncryptedPassword(t *testing.T) {
	// Round-trip the rc.53 v2 envelope with a fresh test-only key.
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(der)
	kid := hex.EncodeToString(digest[:16])
	data, err := json.Marshal(map[string]any{"enabled": true, "kid": kid, "public_key": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))})
	if err != nil {
		t.Fatal(err)
	}
	m := testManager(t, panelStep{plainKey.route, string(data)})
	c, err := m.client(123, managedMarker)
	if err != nil {
		t.Fatal(err)
	}
	defer c.http.CloseIdleConnections()
	password := strings.Repeat("密", 100)
	fields, err := c.passwordFields(t.Context(), password, true)
	if err != nil || fields["encryption_key_id"] != kid || fields["password"] != nil {
		t.Fatal("expected only encrypted password")
	}
	value, _ := fields["password_encrypted"].(string)
	parts := strings.Split(value, ".")
	if len(parts) != 4 || parts[0] != "v2" {
		t.Fatal("incorrect envelope")
	}
	decode := func(s string) []byte {
		data, e := base64.StdEncoding.DecodeString(s)
		if e != nil {
			t.Fatal(e)
		}
		return data
	}
	key, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, private, decode(parts[1]), []byte("password-v2"))
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, decode(parts[2]), decode(parts[3]), []byte("password-v2:"+kid))
	if err != nil || string(plain) != password {
		t.Fatal("envelope round-trip failed")
	}
}
