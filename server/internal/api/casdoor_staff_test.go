package api

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hikariming/dsh-ee/server/internal/oidc"
)

func TestCasdoorStaffFile(t *testing.T) {
	if c, err := LoadCasdoorStaff(""); c != nil || err != nil {
		t.Fatal("opt-in only")
	}
	file := filepath.Join(t.TempDir(), "staff.json")
	valid := `{"issuer":"https://login.example.org/","organization":"staff","clientId":"ee","clientSecret":"cas-private","feishuAppId":"app","feishuAppSecret":"fs-private","autoCreate":true}`
	for _, raw := range []string{"", valid + valid, strings.Replace(valid, "https:", "http:", 1), strings.Replace(valid, "login.", "user@login.", 1), strings.Replace(valid, "fs-private", "", 1), strings.Replace(valid, "autoCreate", "autocraete", 1)} {
		if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadCasdoorStaff(file); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("invalid config accepted or leaked")
		}
	}
	if err := os.WriteFile(file, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadCasdoorStaff(file)
	if err != nil || !c.AutoCreate || c.ClientSecret != "cas-private" || c.FeishuAppSecret != "fs-private" || c.Issuer != "https://login.example.org" {
		t.Fatal("staff settings")
	}
	for _, v := range []any{c, c.loginConfig(), oidcView{Config: *c.loginConfig()}} {
		b, err := json.Marshal(v)
		if err != nil || strings.Contains(string(b), "private") {
			t.Fatal("secret in response")
		}
	}
}

func TestCasdoorStaffClaims(t *testing.T) {
	c := &CasdoorStaff{Issuer: "https://sso.example.org", Organization: "staff", ClientID: "employee", FeishuAppID: "app"}
	base := oidc.Claims{"sub": "abc", "owner": "staff", "tokenType": "id-token", "lark": "ou_alpha", "aud": "employee", "name": "test"}
	if id, ok := c.identity(base); !ok || id.Subject != "abc" || id.FeishuOpenID != "ou_alpha" || id.Issuer != c.Issuer {
		t.Fatal("bound employee rejected")
	}
	for k, v := range map[string]any{"sub": "", "owner": "customer", "tokenType": "access-token", "lark": nil, "azp": "other", "isForbidden": true, "isDeleted": true, "isGuest": true, "aud": []any{"employee", "other"}} {
		claims := maps.Clone(base)
		claims[k] = v
		if _, ok := c.identity(claims); ok {
			t.Errorf("accepted bad %s", k)
		}
	}
	p := &oidc.Provider{Issuer: c.Issuer, AuthURL: c.Issuer + "/auth", TokenURL: c.Issuer + "/token", JWKSURL: c.Issuer + "/keys"}
	if !staffEndpoints(p, c.Issuer) {
		t.Fatal("same-origin endpoints")
	}
	for _, u := range []string{"https://sso.example.org.evil.example/token", "http://sso.example.org/token", "https://unsafe@sso.example.org/token"} {
		p.TokenURL = u
		if staffEndpoints(p, c.Issuer) {
			t.Error("accepted untrusted token endpoint")
		}
	}
}
