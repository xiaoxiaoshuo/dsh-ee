package api_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/hikariming/dsh-ee/server/internal/api"
)

func TestCasdoorDeviceSession(t *testing.T) {
	idp := newFakeIdP(t)
	f := newPrincipalFixtureWith(t, func(opt *api.Options) {
		opt.Casdoor = &api.CasdoorStaff{
			Organization: "staff", Name: "Employee", Issuer: idp.URL,
			ClientID: "dsh-ee", ClientSecret: "idp-secret", AutoCreate: true,
		}
		opt.OIDCClient = idp.Client()
	})
	c := noFollow(newClient(t, f.ts.URL))
	const device = "/device?code=BCDF-GHJK"
	for _, ex := range []struct{ next, reuse, prompt string }{
		{"/apps", "1", ""},
		{"/device?code=BCDF-GHJK&next=bad", "1", ""},
		{"//another.example/device", "1", ""},
		{device, "", ""},
		{"/get-started", "1", "none"},
		{"/device", "1", "none"},
		{device, "1", "none"},
	} {
		args := url.Values{"next": {ex.next}, "use_session": {ex.reuse}}
		resp := c.open(t, f.ts.URL+"/api/auth/oidc/start?"+args.Encode())
		dest, err := url.Parse(resp.Header.Get("Location"))
		if err != nil || resp.StatusCode != http.StatusFound || dest.Path != "/authorize" {
			t.Fatal("OIDC authorization did not start")
		}
		q := dest.Query()
		if ex.prompt == "none" && (resp.Header.Get("Cache-Control") != "no-store" ||
			resp.Header.Get("Referrer-Policy") != "no-referrer") {
			t.Fatal("a session reuse redirect must never be cached or send a device referrer")
		}
		if q.Get("prompt") != ex.prompt || q.Get("state") == "" || q.Get("nonce") == "" ||
			q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" ||
			q.Get("next") != "" || q.Get("code") != "" {
			t.Fatalf("unexpected authorization parameters for %q", ex.next)
		}
	}
}

func TestCasdoorDeviceSessionRecovery(t *testing.T) {
	idp := newFakeIdP(t)
	f := newPrincipalFixtureWith(t, func(opt *api.Options) {
		opt.Casdoor = &api.CasdoorStaff{
			Organization: "staff", Name: "Employee", Issuer: idp.URL,
			ClientID: "dsh-ee", ClientSecret: "idp-secret", AutoCreate: true,
		}
		opt.OIDCClient = idp.Client()
	})
	const device = "/device?code=BCDF-GHJK"
	for _, tc := range []struct {
		name, next, reuse, failure string
		retry                      bool
	}{
		{"first login", device, "1", "login_required", true},
		{"expired session", "/get-started", "1", "interaction_required", true},
		{"manual code", "/device", "1", "login_required", true},
		{"choose account", device, "1", "account_selection_required", true},
		{"request consent", device, "1", "consent_required", true},
		{"explicit sign in", device, "", "login_required", false},
		{"employee cancelled", device, "1", "access_denied", false},
		{"provider failure", device, "1", "server_error", false},
		{"ambiguous error", device, "1", "login_required&error=access_denied", false},
		{"mixed result", device, "1", "login_required&code=other", false},
		{"ordinary application", "/apps", "1", "login_required", false},
		{"non-device query", device + "&untrusted=1", "1", "login_required", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := noFollow(newClient(t, f.ts.URL))
			start := f.ts.URL + "/api/auth/oidc/start?"
			callback := f.ts.URL + "/api/auth/oidc/callback?"
			first := c.open(t, start+url.Values{"next": {tc.next}, "use_session": {tc.reuse}}.Encode())
			dest, err := url.Parse(first.Header.Get("Location"))
			if err != nil || dest.Query().Get("state") == "" {
				t.Fatal("missing original state")
			}
			// Callback query parameters must not select a destination, login mode or identity.
			failed := callback + "error=" + tc.failure + "&state=" + url.QueryEscape(dest.Query().Get("state")) +
				"&next=%2Fapps&use_session=1&provider=feishu&bind=1"
			resp := c.open(t, failed)
			back, err := url.Parse(resp.Header.Get("Location"))
			if err != nil || resp.StatusCode != http.StatusFound || back.IsAbs() ||
				resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
				t.Fatal("expected private same-site redirect")
			}
			if tc.retry {
				if back.Path != "/api/auth/oidc/start" || back.RawQuery != (url.Values{"next": {tc.next}}).Encode() {
					t.Fatal("retry did not preserve exactly the original device destination")
				}
				again := c.open(t, f.ts.URL+back.String())
				redirect, err := url.Parse(again.Header.Get("Location"))
				if err != nil || redirect.Path != "/authorize" || redirect.Host != dest.Host ||
					again.Header.Get("Cache-Control") != "no-store" || again.Header.Get("Referrer-Policy") != "no-referrer" {
					t.Fatal("interactive login did not go to the original provider")
				}
				q := redirect.Query()
				if q.Has("prompt") || q.Has("next") || q.Has("code") || q.Get("code_challenge_method") != "S256" {
					t.Fatal("interactive login must not be silent or expose device parameters")
				}
				for _, key := range []string{"state", "nonce", "code_challenge"} {
					if q.Get(key) == "" || q.Get(key) == dest.Query().Get(key) {
						t.Fatalf("missing or reused %s", key)
					}
				}
				back, err = url.Parse(c.open(t, callback+"error=login_required&state="+url.QueryEscape(q.Get("state"))).Header.Get("Location"))
				if err != nil || back.Query().Get("next") != tc.next {
					t.Fatal("interactive error lost device destination")
				}
			}
			if back.Path != "/login" || back.Query().Get("oidc_error") == "" || back.Query().Has("use_session") {
				t.Fatal("automatic retry must stop after one attempt, refusal or explicit sign-in")
			}
			replay, _ := url.Parse(c.open(t, failed).Header.Get("Location"))
			if replay.Path != "/login" || replay.Query().Has("next") {
				t.Fatal("a stale callback must not start another request or restore a device")
			}
		})
	}
}
