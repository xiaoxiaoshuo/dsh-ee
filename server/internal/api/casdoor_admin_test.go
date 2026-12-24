package api_test

import (
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/hikariming/dsh-ee/server/internal/api"
	"github.com/hikariming/dsh-ee/server/internal/secret"
	"github.com/hikariming/dsh-ee/server/internal/store"
)

func TestCasdoorNoGenericUnbind(t *testing.T) {
	ctx := t.Context()
	st := openTestStore(t)
	password := secret.Token()
	if _, err := api.Bootstrap(ctx, st, "admin", password); err != nil {
		t.Fatal(err)
	}
	id := store.CasdoorIdentity{Issuer: "https://sso.example.org", Subject: "employee", FeishuAppID: "example", FeishuOpenID: "ou_example", DisplayName: "Test Employee"}
	u, created, err := st.ProvisionCasdoor(ctx, id, true)
	if err != nil || !created {
		t.Fatalf("first login: %v", err)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	box, _ := secret.NewBox(key)
	srv := api.New(st, box, api.Options{DataDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	admin := newClient(t, ts.URL)
	status, body := admin.do("POST", "/api/auth/login", map[string]string{"username": "admin", "password": password}, nil)
	expect(t, "admin sign-in", status, 200, body)
	path := fmt.Sprintf("/api/admin/users/%d", u.ID)
	status, body = admin.do("PATCH", path, map[string]bool{"unbind_identity": true}, nil)
	expect(t, "reject generic unbind", status, 409, body)
	again, created, err := st.ProvisionCasdoor(ctx, id, false)
	if err != nil || created || again.ID != u.ID {
		t.Fatalf("identity was lost: %v", err)
	}
	status, body = admin.do("PATCH", path, map[string]bool{"disabled": true}, nil)
	expect(t, "disable managed employee", status, 200, body)
	if _, _, err = st.ProvisionCasdoor(ctx, id, true); err == nil {
		t.Fatal("disabled account allowed")
	}
}
