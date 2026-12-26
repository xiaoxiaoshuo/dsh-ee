package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/hikariming/dsh-ee/server/internal/rbac"
	"github.com/hikariming/dsh-ee/server/internal/secret"
)

// CasdoorIdentity 只接收服务端核验过的 OIDC 身份和同一飞书应用实时读取的在职员工信息。
// Username 仅用于检测与原有账号的重名，不用于认领账号。
type CasdoorIdentity struct {
	Issuer, Subject           string
	FeishuAppID, FeishuOpenID string
	Username, DisplayName     string
	Department                string
}

func (id CasdoorIdentity) subjects() (string, string, error) {
	for _, key := range []string{id.Issuer, id.Subject, id.FeishuAppID, id.FeishuOpenID} {
		if key == "" || key != strings.TrimSpace(key) || strings.ContainsRune(key, 0) || !utf8.ValidString(key) {
			return "", "", ErrConflict
		}
	}
	// user_identities.subject 是二进制唯一键。两组标识均带作用域，保留大小写，不存原文。
	return "casdoor:" + secret.Hash(id.Issuer+"\x00"+id.Subject),
		casdoorFeishuSubject(id.FeishuAppID, id.FeishuOpenID), nil
}

func casdoorFeishuSubject(appID, openID string) string {
	return "casdoor_feishu:" + secret.Hash(appID+"\x00"+openID)
}

// ProvisionCasdoor 原子开通普通员工，或在两条身份仍指向同一账号时更新目录资料。
// 已禁用、解绑不完整或任一标识冲突均拒绝。返回值 created 只在首次开通时为真。
func (s *Store) ProvisionCasdoor(ctx context.Context, id CasdoorIdentity, autoCreate bool) (*User, bool, error) {
	cd, fs, err := id.subjects()
	if err != nil {
		return nil, false, err
	}
	id.DisplayName = strings.TrimSpace(id.DisplayName)
	id.Department = strings.TrimSpace(id.Department)
	// 不能截断部门名，否则可能误中授权范围。
	if id.DisplayName == "" || !utf8.ValidString(id.DisplayName) || !utf8.ValidString(id.Department) ||
		strings.ContainsRune(id.DisplayName, 0) || strings.ContainsRune(id.Department, 0) ||
		utf8.RuneCountInString(id.DisplayName) > 128 || utf8.RuneCountInString(id.Department) > 128 {
		return nil, false, ErrConflict
	}

	// 预查只用于决定是否需要串行开通，不能据此登录。两个唯一键一起提交或回滚。
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_identities WHERE subject IN (?, ?)", cd, fs).Scan(&n); err != nil {
		return nil, false, err
	}
	if n == 1 {
		return nil, false, ErrConflict
	}
	if n == 0 && !autoCreate {
		return nil, false, ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	var roleID int64
	if n == 0 {
		// 用开通时必需的内置员工角色行，在多个实例间串行执行重名检查和首次写入。
		// 等锁时另一次登录可能已开通，下面必须重新查两把键。普通登录不锁角色。
		if err = tx.QueryRowContext(ctx, "SELECT id FROM roles WHERE code=? AND builtin=1 AND is_super=0 FOR UPDATE", rbac.RoleMember).Scan(&roleID); err != nil {
			return nil, false, err
		}
	}

	u, err := scanUser(tx.QueryRowContext(ctx, `SELECT `+userColumns("u.")+`
		FROM user_identities c JOIN user_identities f ON f.user_id=c.user_id
		JOIN users u ON u.id=c.user_id
		WHERE c.provider='casdoor' AND c.subject=? AND c.via=?
		AND f.provider='casdoor_feishu' AND f.subject=? AND f.via=? FOR UPDATE`, cd, IdentityHome, fs, IdentityHome))
	created := false
	switch {
	case err == nil:
		if u.Disabled || u.ExternalDN != cd || u.AccountType != AccountHuman || u.AuthSource != AuthOIDC {
			return nil, false, ErrConflict
		}
		// 包括调离原部门的情形，目录返回空部门时清空旧值，保留本地角色及额度。
		if u.DisplayName != id.DisplayName || u.Department != id.Department {
			if _, err := tx.ExecContext(ctx, "UPDATE users SET display_name=?, department=?, updated_at=? WHERE id=?",
				id.DisplayName, id.Department, now(), u.ID); err != nil {
				return nil, false, err
			}
			u.DisplayName, u.Department = id.DisplayName, id.Department
		}
	case !errors.Is(err, ErrNotFound):
		return nil, false, err
	case n != 0:
		return nil, false, ErrConflict
	default:
		u, err = createCasdoorUser(ctx, tx, id, cd, fs, roleID)
		if err != nil {
			if isDuplicate(err) || errors.Is(err, ErrDuplicate) {
				return nil, false, ErrConflict
			}
			return nil, false, err
		}
		created = true
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return u, created, nil
}

func createCasdoorUser(ctx context.Context, tx *sql.Tx, id CasdoorIdentity, cd, fs string, roleID int64) (*User, error) {
	// 旧版登录用未加签发方的 sub 或飞书直接身份。遇到既有员工交给管理员核实，绝不按姓名合并。
	var conflict bool
	legacy := "feishu:" + id.FeishuOpenID
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE
		username IN (?, ?, ?) OR display_name=? OR (auth_source=? AND external_dn IN (?, ?, ?)))
		OR EXISTS(SELECT 1 FROM user_identities WHERE subject=?)`,
		id.DisplayName, strings.TrimSpace(id.Username), id.Subject, id.DisplayName, AuthOIDC, cd, id.Subject, legacy, legacy).Scan(&conflict)
	if err != nil {
		return nil, err
	}
	if conflict {
		return nil, ErrConflict
	}
	u := &User{
		Username:    "cd-" + strings.TrimPrefix(cd, "casdoor:")[:32],
		DisplayName: id.DisplayName, Department: id.Department,
		AuthSource: AuthOIDC, ExternalDN: cd,
	}
	if err = createUserWithDefaultQuota(ctx, tx, u); err != nil {
		return nil, err
	}
	t := now()
	if _, err = tx.ExecContext(ctx, `INSERT INTO user_identities (user_id, provider, subject, via, created_at, updated_at)
		VALUES (?, 'casdoor', ?, ?, ?, ?), (?, 'casdoor_feishu', ?, ?, ?, ?)`,
		u.ID, cd, IdentityHome, t, t, u.ID, fs, IdentityHome, t, t); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO user_roles (user_id, role_id) VALUES (?, ?)", u.ID, roleID); err != nil {
		return nil, err
	}
	return u, nil
}
