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
		if ex.next != device || ex.reuse == "" {
			continue
		}
		callback := f.ts.URL + "/api/auth/oidc/callback?error=login_required&state=" + url.QueryEscape(q.Get("state"))
		back, err := url.Parse(c.open(t, callback).Header.Get("Location"))
		if err != nil || back.Path != "/login" || back.Query().Get("next") != device ||
			back.Query().Get("oidc_error") == "" || back.Query().Get("use_session") != "" {
			t.Fatal("interactive retry must return to the original device without a silent retry")
		}
		repeat, _ := url.Parse(c.open(t, callback).Header.Get("Location"))
		if repeat.Query().Get("next") != "" {
			t.Fatal("a consumed OIDC state must not restore a device destination")
		}
	}
}
