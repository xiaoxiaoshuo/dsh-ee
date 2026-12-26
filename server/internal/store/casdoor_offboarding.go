package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/hikariming/dsh-ee/server/internal/rbac"
)

// CasdoorOffboardingGuard 只用于已经验签的飞书离职通知。查到账号与提交停用之间
// 可能发生身份解绑、重新启用或提权，故所有约束都要在 UPDATE 上再次验证。
type CasdoorOffboardingGuard struct {
	subject  string
	occurred time.Time
}

func (g *CasdoorOffboardingGuard) constrain(q string, args []any) (string, []any) {
	// 与管理模式共用权限规则，未知权限按管理权限保护。
	employee := make([]any, 0)
	for _, p := range rbac.Catalog {
		if !rbac.IsAdminPerm(p.Code) {
			employee = append(employee, p.Code)
		}
	}
	args = append(args, g.occurred, AccountHuman, AuthOIDC, g.subject,
		IdentityHome, IdentityHome, g.occurred, g.occurred, rbac.RoleSuper)
	return q + ` AND users.disabled = 0
		AND (users.reenabled_at IS NULL OR users.reenabled_at < ?)
		AND users.account_type = ? AND users.auth_source = ? AND users.external_dn LIKE 'casdoor:%'
		AND EXISTS (
			SELECT 1 FROM user_identities f JOIN user_identities c ON c.user_id = f.user_id
			WHERE f.user_id = users.id AND f.provider = 'casdoor_feishu' AND f.subject = ? AND f.via = ?
			AND c.provider = 'casdoor' AND c.subject = users.external_dn AND c.via = ?
			AND f.created_at <= ? AND c.created_at <= ?)
		AND NOT EXISTS (
			SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id
			LEFT JOIN role_permissions rp ON rp.role_id = r.id
			WHERE ur.user_id = users.id AND (r.is_super = 1 OR r.code = ?
				OR rp.permission_code NOT IN (` + placeholders(len(employee)) + `)))`, append(args, employee...)
}

// CasdoorOffboardingTarget 不按姓名、邮箱、工号匹配，也不创建账号。
// 只读取绑定到当前飞书应用且与 Casdoor 主身份仍成对的员工。
func (s *Store) CasdoorOffboardingTarget(ctx context.Context, appID, openID string, occurred time.Time) (*User, *CasdoorOffboardingGuard, error) {
	if appID == "" || !strings.HasPrefix(openID, "ou_") || len(openID) <= 3 ||
		strings.ContainsRune(appID, 0) || strings.ContainsRune(openID, 0) || occurred.IsZero() {
		return nil, nil, ErrNotFound
	}
	g := &CasdoorOffboardingGuard{subject: casdoorFeishuSubject(appID, openID), occurred: occurred.UTC()}
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns("u.")+`
		FROM user_identities f JOIN users u ON u.id = f.user_id
		JOIN user_identities c ON c.user_id = u.id
		WHERE f.provider = 'casdoor_feishu' AND f.subject = ? AND f.via = ? AND f.created_at <= ?
		AND c.provider = 'casdoor' AND c.subject = u.external_dn AND c.via = ? AND c.created_at <= ?
		AND u.account_type = ? AND u.auth_source = ? AND u.external_dn LIKE 'casdoor:%'`,
		g.subject, IdentityHome, g.occurred, IdentityHome, g.occurred, AccountHuman, AuthOIDC))
	if err != nil {
		return nil, nil, err
	}
	return u, g, nil
}

// 与账号停用和 New API 停用任务同事务。重新启用员工也不能复活离职前的凭据。
func revokeEmployeeCredentials(ctx context.Context, tx *sql.Tx, userID int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ?", userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE device_codes SET status = 'denied', token_sealed = NULL WHERE user_id = ? AND status = 'approved'", userID); err != nil {
		return err
	}
	t := now()
	for _, q := range []string{
		"UPDATE embed_sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL",
		"UPDATE access_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL",
		"UPDATE token_refresh_tokens SET revoked_at = ?, successor_sealed = NULL WHERE user_id = ? AND revoked_at IS NULL",
		"UPDATE api_keys SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL",
		"UPDATE npm_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL",
	} {
		if _, err := tx.ExecContext(ctx, q, t, userID); err != nil {
			return err
		}
	}
	return nil
}
