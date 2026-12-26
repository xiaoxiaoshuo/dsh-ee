package store

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/hikariming/dsh-ee/server/internal/rbac"
)

func TestCasdoorOffboardingAfterReenable(t *testing.T) {
	a, b := ephemeralTestStores(t)
	ctx := t.Context()
	id := testCasdoorEmployee()
	u, _, err := a.ProvisionCasdoor(ctx, id, true)
	if err != nil {
		t.Fatal(err)
	}
	guardAt := func(at time.Time) *CasdoorOffboardingGuard {
		t.Helper()
		_, g, err := a.CasdoorOffboardingTarget(ctx, id.FeishuAppID, id.FeishuOpenID, at)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	recovered := func() sql.NullTime {
		t.Helper()
		var at sql.NullTime
		if err := b.DB().QueryRowContext(ctx, "SELECT reenabled_at FROM users WHERE id = ?", u.ID).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	before := guardAt(now())
	setDisabled := func(disabled bool, lang string) {
		t.Helper()
		if err := b.UpdateUser(ctx, u.ID, UserPatch{Disabled: &disabled, Language: &lang}); err != nil {
			t.Fatal(err)
		}
	}
	setDisabled(false, "en")
	if recovered().Valid {
		t.Fatal("ordinary save recorded as a reactivation")
	}
	setDisabled(true, "en")
	setDisabled(false, "zh")
	at := recovered()
	if !at.Valid {
		t.Fatal("missing reactivation timestamp")
	}
	setDisabled(false, "es")
	if !recovered().Time.Equal(at.Time) {
		t.Fatal("saving an active account changed the reactivation timestamp")
	}
	disabled := true
	for _, guard := range []*CasdoorOffboardingGuard{before, guardAt(at.Time)} {
		if err := a.UpdateUser(ctx, u.ID, UserPatch{Disabled: &disabled, CasdoorGuard: guard}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("departure predating or concurrent with reactivation accepted: %v", err)
		}
	}
	after := guardAt(at.Time.Add(time.Millisecond))
	if err := a.UpdateUser(ctx, u.ID, UserPatch{Disabled: &disabled, CasdoorGuard: after}); err != nil {
		t.Fatalf("new departure rejected: %v", err)
	}
}

func TestCasdoorOffboardingRechecksBindingAndRole(t *testing.T) {
	a, b := ephemeralTestStores(t)
	ctx := t.Context()
	id := testCasdoorEmployee()
	u, _, err := a.ProvisionCasdoor(ctx, id, true)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	if _, _, err := a.CasdoorOffboardingTarget(ctx, "different-app", id.FeishuOpenID, at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-app lookup: %v", err)
	}
	target, guard, err := a.CasdoorOffboardingTarget(ctx, id.FeishuAppID, id.FeishuOpenID, at)
	if err != nil || target.ID != u.ID {
		t.Fatalf("missing employee: %v", err)
	}
	disabled := true
	patch := UserPatch{Disabled: &disabled, CasdoorGuard: guard}
	reject := func(uid int64) {
		t.Helper()
		if err := a.UpdateUser(ctx, uid, patch); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unexpected result for protected account: %v", err)
		}
		if got, err := b.GetUser(ctx, uid); err != nil || got.Disabled {
			t.Fatalf("protected account changed: %v", err)
		}
	}
	local := &User{Username: "local", DisplayName: u.DisplayName}
	if err := b.CreateUser(ctx, local); err != nil {
		t.Fatal(err)
	}
	reject(local.ID)
	// 另一副本在事件定位账号后授予自定义管理权限。
	role := &Role{Code: "operations", Name: "运营管理", Permissions: []string{rbac.UsersManage}}
	if err := b.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	if err := b.SetUserRoles(ctx, u.ID, []int64{role.ID}); err != nil {
		t.Fatal(err)
	}
	reject(u.ID)
	// 再次提交前员工已解绑，旧身份快照不得触发停用。
	member, err := b.GetRoleByCode(ctx, rbac.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SetUserRoles(ctx, u.ID, []int64{member.ID}); err != nil {
		t.Fatal(err)
	}
	if err := b.DeleteUserIdentities(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	reject(u.ID)
}
