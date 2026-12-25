package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hikariming/dsh-ee/server/internal/rbac"
)

func testCasdoorEmployee() CasdoorIdentity {
	return CasdoorIdentity{
		Issuer: "https://login.example.test", Subject: "Staff-17",
		FeishuAppID: "cli_test", FeishuOpenID: "ou_17", Username: "staff17",
		DisplayName: "测试员工", Department: "销售部",
	}
}

func TestCasdoorScopedKeys(t *testing.T) {
	id := testCasdoorEmployee()
	cd, fs, err := id.subjects()
	if err != nil || !strings.HasPrefix(cd, "casdoor:") || strings.Contains(cd, id.Subject) || strings.Contains(fs, id.FeishuOpenID) {
		t.Fatal("identity keys must be scoped digests")
	}
	other := id
	other.Issuer += "/another"
	other.FeishuAppID += "_other"
	c2, f2, err := other.subjects()
	if err != nil || c2 == cd || f2 == fs {
		t.Fatal("different issuers and applications must produce distinct keys")
	}
	other = id
	other.Subject = strings.ToLower(id.Subject)
	other.FeishuOpenID = strings.ToUpper(id.FeishuOpenID)
	c2, f2, err = other.subjects()
	if err != nil || c2 == cd || f2 == fs {
		t.Fatal("case-sensitive identifiers must remain distinct")
	}
	for _, field := range []*string{&id.Issuer, &id.Subject, &id.FeishuAppID, &id.FeishuOpenID} {
		orig := *field
		for _, value := range []string{"", " ", "a\x00b", " trailing ", "\xff"} {
			*field = value
			if _, _, err := id.subjects(); !errors.Is(err, ErrConflict) {
				t.Fatal("invalid identity accepted")
			}
		}
		*field = orig
	}
}

func TestCasdoorEmployeeConfiguredQuota(t *testing.T) {
	a, b := ephemeralTestStores(t)
	ctx := t.Context()
	id := testCasdoorEmployee()
	if old, err := a.SetDefaultEmployeeMonthlyLimit(ctx, 517203, 0); err != nil || old != 1_000_000 {
		t.Fatalf("initial quota: %d %v", old, err)
	}
	u, created, err := b.ProvisionCasdoor(ctx, id, true)
	if err != nil || !created || u.MonthlyTokenLimit == nil || *u.MonthlyTokenLimit != 517203 {
		t.Fatalf("Casdoor did not use the configured quota: created=%v err=%v", created, err)
	}
	if old, err := a.SetDefaultEmployeeMonthlyLimit(ctx, 0, 0); err != nil || old != 517203 {
		t.Fatalf("previous quota: %d %v", old, err)
	}
	again, created, err := b.ProvisionCasdoor(ctx, id, true)
	if err != nil || created || again.ID != u.ID || again.MonthlyTokenLimit == nil || *again.MonthlyTokenLimit != 517203 {
		t.Fatalf("Casdoor reset the existing employee quota: created=%v err=%v", created, err)
	}
	id.Subject, id.FeishuOpenID, id.Username = "another-employee", "ou_another", "staff18"
	id.DisplayName = "另一位测试员工"
	newcomer, created, err := a.ProvisionCasdoor(ctx, id, true)
	if err != nil || !created || newcomer.MonthlyTokenLimit == nil || *newcomer.MonthlyTokenLimit != 0 {
		t.Fatalf("Casdoor ignored a zero default: created=%v err=%v", created, err)
	}
}

func TestCasdoorConcurrentProvision(t *testing.T) {
	a, b := ephemeralTestStores(t)
	ctx := context.Background()
	id := testCasdoorEmployee()
	if _, _, err := a.ProvisionCasdoor(ctx, id, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("auto-create disabled, got %v", err)
	}
	type result struct {
		user    *User
		created bool
		err     error
	}
	const concurrent = 16
	start := make(chan struct{})
	results := make(chan result, concurrent)
	for i := range concurrent {
		s := []*Store{a, b}[i%2]
		go func() {
			<-start
			u, created, err := s.ProvisionCasdoor(ctx, id, true)
			results <- result{u, created, err}
		}()
	}
	close(start)
	var uid int64
	var numCreated int
	for range concurrent {
		r := <-results
		if r.err != nil || r.user == nil {
			t.Errorf("concurrent login failed: %v", r.err)
			continue
		}
		if uid == 0 {
			uid = r.user.ID
		}
		if uid == 0 || r.user.ID != uid {
			t.Errorf("uid = %d, want %d", r.user.ID, uid)
		}
		if r.created {
			numCreated++
		}
	}
	if n, err := a.CountUsers(ctx); err != nil || n != 1 || numCreated != 1 {
		t.Fatalf("users=%d created=%d err=%v", n, numCreated, err)
	}
	u, err := a.GetUser(ctx, uid)
	if err != nil || u.MonthlyTokenLimit == nil || *u.MonthlyTokenLimit != 1_000_000 || u.AuthSource != AuthOIDC || u.PasswordHash != "" || u.AccountType != AccountHuman {
		t.Fatalf("unexpected initial account, err=%v", err)
	}
	if access, err := a.UserAccess(ctx, uid); err != nil || access.Super || len(access.RoleCodes) != 1 || access.RoleCodes[0] != rbac.RoleMember {
		t.Fatalf("expected member only, err=%v", err)
	}
	if rows, err := a.ListUserIdentities(ctx, uid); err != nil || len(rows) != 2 {
		t.Fatalf("expected two bound identities, err=%v", err)
	}

	// 再次登录只刷新来自目录的资料。员工被移除的角色不能被补回，已分配的额度不能被重置。
	if err := a.SetUserRoles(ctx, uid, nil); err != nil {
		t.Fatal(err)
	}
	limit := int64(812)
	if err := a.SetUserQuota(ctx, uid, UserQuotaPatch{MonthlyTokenLimit: &limit}); err != nil {
		t.Fatal(err)
	}
	id.DisplayName, id.Department, id.Username = "测试员工改名", "", "renamed"
	again, created, err := b.ProvisionCasdoor(ctx, id, false)
	if err != nil || created || again.ID != uid || again.Username != u.Username || again.MonthlyTokenLimit == nil || *again.MonthlyTokenLimit != limit {
		t.Fatalf("existing account not preserved, err=%v", err)
	}
	if got, err := a.GetUser(ctx, uid); err != nil || got.DisplayName != id.DisplayName || got.Department != "" {
		t.Fatalf("directory update not persisted, err=%v", err)
	}
	if access, err := a.UserAccess(ctx, uid); err != nil || len(access.RoleCodes) != 0 {
		t.Fatalf("removed roles restored, err=%v", err)
	}
}

func TestCasdoorRejectsConflictsAndDisabledUsers(t *testing.T) {
	a, _ := ephemeralTestStores(t)
	ctx := context.Background()
	id := testCasdoorEmployee()
	u, _, err := a.ProvisionCasdoor(ctx, id, true)
	if err != nil {
		t.Fatal(err)
	}
	conflict := func(candidate CasdoorIdentity) {
		t.Helper()
		if got, created, err := a.ProvisionCasdoor(ctx, candidate, true); !errors.Is(err, ErrConflict) || got != nil || created {
			t.Fatalf("expected rejection, created=%v err=%v", created, err)
		}
	}
	for _, mutate := range []func(*CasdoorIdentity){
		func(x *CasdoorIdentity) { x.Issuer += "/other" },
		func(x *CasdoorIdentity) { x.Subject += "1" },
		func(x *CasdoorIdentity) { x.FeishuAppID += "_other" },
		func(x *CasdoorIdentity) { x.FeishuOpenID += "1" },
		func(x *CasdoorIdentity) { x.Department = strings.Repeat("部", 129) },
	} {
		x := id
		x.DisplayName = "不能覆盖"
		mutate(&x)
		conflict(x)
	}
	other := id
	other.Subject, other.FeishuOpenID = "Staff-18", "ou_18"
	conflict(other) // 同名不自动合并
	other.DisplayName = "另一员工"
	if _, _, err := a.ProvisionCasdoor(ctx, other, true); err != nil {
		t.Fatal(err)
	}
	other.FeishuOpenID = id.FeishuOpenID
	conflict(other) // 两个有效身份来自不同账号
	disabled := true
	if err := a.UpdateUser(ctx, u.ID, UserPatch{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	conflict(id)
	if got, err := a.GetUser(ctx, u.ID); err != nil || !got.Disabled || got.DisplayName != id.DisplayName {
		t.Fatalf("account modified on rejected login, err=%v", err)
	}
	if n, err := a.CountUsers(ctx); err != nil || n != 2 {
		t.Fatalf("users=%d err=%v", n, err)
	}
}

func TestCasdoorNeverClaimsExistingAccounts(t *testing.T) {
	a, _ := ephemeralTestStores(t)
	ctx := context.Background()
	id := testCasdoorEmployee()
	u := &User{Username: "old-account", DisplayName: id.DisplayName}
	if err := a.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", u.Username} {
		id.Username = name
		if _, _, err := a.ProvisionCasdoor(ctx, id, true); !errors.Is(err, ErrConflict) {
			t.Fatalf("expected local conflict, got %v", err)
		}
		id.DisplayName = "新名字"
	}
	if got, err := a.GetUser(ctx, u.ID); err != nil || got.AuthSource != AuthLocal || got.ExternalDN != "" {
		t.Fatalf("local account unexpectedly changed, err=%v", err)
	}
	if err := a.LinkIdentity(ctx, u.ID, "feishu", "feishu:"+id.FeishuOpenID, IdentityExplicit, "", ""); err != nil {
		t.Fatal(err)
	}
	id.Username = "new-name"
	if _, _, err := a.ProvisionCasdoor(ctx, id, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected existing Feishu binding conflict, got %v", err)
	}
	if n, err := a.CountUsers(ctx); err != nil || n != 1 {
		t.Fatalf("users=%d err=%v", n, err)
	}
}

func TestCasdoorConcurrentConflictingSubjects(t *testing.T) {
	a, b := ephemeralTestStores(t)
	ctx := context.Background()
	x := testCasdoorEmployee()
	y := x
	// 两个不同的 Casdoor 主体同时携带同一个飞书身份，禁止建重或遗留半开通的账号。
	y.Subject, y.Username, y.DisplayName = "other-subject", "other-username", "不同姓名"
	start := make(chan struct{})
	out := make(chan error, 2)
	login := func(s *Store, candidate CasdoorIdentity) {
		<-start
		_, _, err := s.ProvisionCasdoor(ctx, candidate, true)
		out <- err
	}
	go login(a, x)
	go login(b, y)
	close(start)
	first, second := <-out, <-out
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, ErrConflict) {
		t.Fatalf("expected one successful login and one conflict, got %v and %v", first, second)
	}
	if n, err := a.CountUsers(ctx); err != nil || n != 1 {
		t.Fatalf("users=%d err=%v", n, err)
	}
}
