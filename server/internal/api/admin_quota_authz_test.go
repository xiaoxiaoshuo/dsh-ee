package api_test

import (
	"context"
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

// 建账号时显式设置 / 清空月度额度需要「分配额度」权限，审计要记下额度。
func TestCreateUserQuotaAuthz(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	if _, err := api.Bootstrap(ctx, st, "admin", adminPassword); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	box, _ := secret.NewBox(key)
	ts := httptest.NewServer(api.New(st, box, api.Options{}, slog.New(slog.NewTextHandler(io.Discard, nil))).Handler())
	defer ts.Close()

	login := func(user, pw string) *client {
		c := newClient(t, ts.URL)
		code, body := c.do("POST", "/api/auth/login", map[string]string{"username": user, "password": pw}, nil)
		expect(t, "登录 "+user, code, 200, body)
		return c
	}
	admin := login("admin", adminPassword)

	createRole := func(code string, perms ...string) int64 {
		t.Helper()
		code2, body := admin.do("POST", "/api/admin/roles", map[string]any{"code": code, "name": code, "permissions": perms}, nil)
		expect(t, "建角色 "+code, code2, 201, body)
		return decode[struct{ ID int64 }](t, body).ID
	}
	hrRole := createRole("hr", "users.manage")
	quotaRole := createRole("hr-quota", "users.manage", "quotas.manage")
	for _, u := range []struct {
		name string
		role int64
	}{{"hr1", hrRole}, {"hrq1", quotaRole}} {
		code, body := admin.do("POST", "/api/admin/users", map[string]any{
			"username": u.name, "password": u.name + "-password-1", "role_ids": []int64{u.role},
		}, nil)
		expect(t, "建管理员 "+u.name, code, 201, body)
	}
	hr := login("hr1", "hr1-password-1")
	hrq := login("hrq1", "hrq1-password-1")

	for _, verb := range []string{"GET", "PUT"} {
		code, body := hr.do(verb, "/api/admin/quotas/default", map[string]int64{"monthly_token_limit": 0}, nil)
		expect(t, "只有建号权限不能读写新员工默认额度", code, 403, body)
	}

	// 只有 users.manage：显式设置（含 0）或清空额度都拒绝
	for _, limit := range []any{nil, 0, 1000} {
		code, body := hr.do("POST", "/api/admin/users", map[string]any{
			"username": "blocked", "password": "blocked-password-1", "monthly_token_limit": limit,
		}, nil)
		expect(t, fmt.Sprintf("users.manage 建号设额度 %v", limit), code, 403, body)
	}
	// 不传额度字段时，普通员工使用统一默认值
	code, body := hr.do("POST", "/api/admin/users", map[string]any{"username": "default-quota", "password": "default-quota-pass-1"}, nil)
	expect(t, "默认额度建号", code, 201, body)
	if u := decode[store.User](t, body); u.MonthlyTokenLimit == nil || *u.MonthlyTokenLimit != 1_000_000 {
		t.Fatalf("新账号默认额度应为 100 万：%s", body)
	}

	// 有 quotas.manage：可以显式不限额，也可以设具体额度
	code, body = hrq.do("POST", "/api/admin/users", map[string]any{
		"username": "unlimited", "password": "unlimited-password-1", "monthly_token_limit": nil,
	}, nil)
	expect(t, "有额度权限建不限额账号", code, 201, body)
	if u := decode[store.User](t, body); u.MonthlyTokenLimit != nil {
		t.Fatalf("显式 null 应是不限额：%s", body)
	}
	code, body = hrq.do("POST", "/api/admin/users", map[string]any{
		"username": "limited", "password": "limited-password-1", "monthly_token_limit": 2000,
	}, nil)
	expect(t, "有额度权限建限额账号", code, 201, body)
	if u := decode[store.User](t, body); u.MonthlyTokenLimit == nil || *u.MonthlyTokenLimit != 2000 {
		t.Fatalf("额度没生效：%s", body)
	}

	// 审计记录建号时的额度
	code, body = admin.do("GET", "/api/admin/audit?action=user.create&limit=100", nil, nil)
	expect(t, "审计列表", code, 200, body)
	logs := decode[struct{ Logs []store.AuditLog }](t, body).Logs
	quotaOf := func(username string) (any, bool) {
		for _, l := range logs {
			if l.Target == username {
				v, ok := l.Detail["monthly_token_limit"]
				return v, ok
			}
		}
		return nil, false
	}
	if v, ok := quotaOf("default-quota"); !ok || v != float64(1_000_000) {
		t.Fatalf("默认额度建号的审计额度不对：%v %v", v, ok)
	}
	if v, ok := quotaOf("unlimited"); !ok || v != nil {
		t.Fatalf("不限额建号的审计额度应为 null：%v %v", v, ok)
	}
	if v, ok := quotaOf("limited"); !ok || fmt.Sprint(v) != "2000" {
		t.Fatalf("限额建号的审计额度不对：%v %v", v, ok)
	}

	code, body = hrq.do("PUT", "/api/admin/quotas/default", map[string]int64{"monthly_token_limit": 654321}, nil)
	expect(t, "额度管理员可以修改默认额度", code, 200, body)
	code, body = hr.do("POST", "/api/admin/users", map[string]any{"username": "inherits-quota", "auth_source": "ldap"}, nil)
	expect(t, "只有建号权限也能按配置开通", code, 201, body)
	assertEmployeeQuota(t, st, "inherits-quota", 654321)
	assertEmployeeQuota(t, st, "limited", 2000)
	assertEmployeeQuota(t, st, "default-quota", 1_000_000)
}

func assertEmployeeQuota(t *testing.T, st *store.Store, username string, expected int64) {
	t.Helper()
	u, err := st.GetUserByUsername(t.Context(), username)
	if err != nil {
		t.Fatalf("查询 %s 失败：%v", username, err)
	}
	if u.MonthlyTokenLimit == nil || *u.MonthlyTokenLimit != expected {
		t.Fatalf("%s 的额度应为 %d，实际为 %v", username, expected, u.MonthlyTokenLimit)
	}
}

func TestDefaultEmployeeQuota(t *testing.T) {
	f := newPrincipalFixture(t)
	const endpoint = "/api/admin/quotas/default"
	check := func(want int64) {
		t.Helper()
		code, body := f.admin.do("GET", endpoint, nil, nil)
		expect(t, "读取新员工默认额度", code, 200, body)
		got := decode[map[string]int64](t, body)
		if limit, ok := got["monthly_token_limit"]; !ok || limit != want {
			t.Fatalf("期望月额度 %d，得到 %s", want, body)
		}
	}
	put := func(limit any, want int) {
		t.Helper()
		code, body := f.admin.do("PUT", endpoint, map[string]any{"monthly_token_limit": limit}, nil)
		expect(t, "设置新员工默认额度", code, want, body)
	}
	code, body := newClient(t, f.ts.URL).do("GET", endpoint, nil, nil)
	expect(t, "匿名不可读默认额度", code, 401, body)
	check(1_000_000)
	code, body = f.admin.do("PUT", endpoint, map[string]any{}, nil)
	expect(t, "默认额度不可省略", code, 400, body)
	for _, invalid := range []any{nil, -1, 1.5, "100", true, store.MaxEmployeeMonthlyLimit + 1} {
		put(invalid, 400)
	}
	check(1_000_000)
	put(123456, 200)
	check(123456)
	code, body = f.admin.do("GET", "/api/admin/audit?action=user.quota_default", nil, nil)
	expect(t, "修改默认额度审计", code, 200, body)
	logs := decode[struct{ Logs []store.AuditLog }](t, body).Logs
	if len(logs) != 1 || logs[0].Detail["previous_monthly_token_limit"] != float64(1_000_000) || logs[0].Detail["monthly_token_limit"] != float64(123456) {
		t.Fatalf("默认值的变更记录不完整：%s", body)
	}
	for _, tc := range []struct {
		name string
		args map[string]any
		want int64
	}{
		{"human-default", map[string]any{"auth_source": "oidc"}, 123456},
		{"human-zero", map[string]any{"auth_source": "ldap", "monthly_token_limit": 0}, 0},
		{"quota-bot", map[string]any{"account_type": "bot"}, 0},
	} {
		tc.args["username"] = tc.name
		code, body = f.admin.do("POST", "/api/admin/users", tc.args, nil)
		expect(t, "新建 "+tc.name, code, 201, body)
		assertEmployeeQuota(t, f.st, tc.name, tc.want)
	}
	put(0, 200)
	check(0)
	code, body = f.admin.do("POST", "/api/admin/users", map[string]any{"username": "paused-default", "auth_source": "saml"}, nil)
	expect(t, "默认值设为 0 后开户", code, 201, body)
	put(1_000_000, 200)
	check(1_000_000)
	assertEmployeeQuota(t, f.st, "paused-default", 0)
	assertEmployeeQuota(t, f.st, "human-default", 123456)
	assertEmployeeQuota(t, f.st, "human-zero", 0)
}
