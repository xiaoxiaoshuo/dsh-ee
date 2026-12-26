package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"
)

const VendorNewAPI = "newapi"

// NewAPIBinding 只保存上游员工令牌的密文。用户名由本地员工 ID 派生，避免两处存储不一致。
type NewAPIBinding struct {
	ProviderID          int64     `json:"provider_id"`
	UserID              int64     `json:"user_id"`
	NewAPIUserID        int64     `json:"new_api_user_id"`
	TokenID             int64     `json:"token_id"`
	Username            string    `json:"username"`
	BaseURL             string    `json:"-"`
	KeyEnc              []byte    `json:"-"`
	VerifiedDisplayName *string   `json:"-"` // Only set from the authenticated New API profile during manual review.
	UpdatedAt           time.Time `json:"updated_at"`
}

// PutNewAPIBinding 允许在启用上游前配置。原位轮换只能换同一员工的令牌，
// 改绑另一个上游账号必须先明确解绑。不能用 ON DUPLICATE KEY UPDATE，
// 否则撞到另一员工的上游 ID / 令牌 ID 时会意外改写对方的密钥。
func (s *Store) PutNewAPIBinding(ctx context.Context, b *NewAPIBinding) error {
	return s.saveNewAPIBinding(ctx, b, "")
}

// A worker must still own its lease when publishing the corresponding key.
func (s *Store) saveNewAPIBinding(ctx context.Context, b *NewAPIBinding, lease string) error {
	if b == nil || b.ProviderID <= 0 || b.UserID <= 0 || b.NewAPIUserID <= 0 || b.TokenID <= 0 ||
		b.BaseURL == "" || len(b.KeyEnc) == 0 || len(b.KeyEnc) > 4096 {
		return ErrConflict
	}
	username := strconv.FormatInt(b.UserID, 10)
	if b.Username != "" && b.Username != username {
		return ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 与上游改址、删除及员工停用争用同一行锁。固定先锁上游再锁员工。
	var vendor, baseURL string
	err = tx.QueryRowContext(ctx, "SELECT vendor, base_url FROM providers WHERE id = ? FOR UPDATE", b.ProviderID).Scan(&vendor, &baseURL)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if vendor != VendorNewAPI || baseURL != b.BaseURL {
		return ErrConflict
	}
	var accountType string
	var disabled bool
	err = tx.QueryRowContext(ctx, "SELECT account_type, disabled FROM users WHERE id = ? FOR UPDATE", b.UserID).Scan(&accountType, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if disabled || accountType != AccountHuman {
		return ErrConflict
	}
	if err := claimBindingOwner(ctx, tx, b, lease); err != nil {
		return err
	}

	var existing int64
	err = tx.QueryRowContext(ctx, "SELECT new_api_user_id FROM newapi_bindings WHERE provider_id = ? AND user_id = ? FOR UPDATE",
		b.ProviderID, b.UserID).Scan(&existing)
	t := now()
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.ExecContext(ctx, `INSERT INTO newapi_bindings
			(provider_id, user_id, new_api_user_id, token_id, base_url, key_enc, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, b.ProviderID, b.UserID, b.NewAPIUserID, b.TokenID, b.BaseURL, b.KeyEnc, t)
	case err != nil:
		return err
	case existing != b.NewAPIUserID:
		return ErrConflict
	default:
		_, err = tx.ExecContext(ctx, `UPDATE newapi_bindings SET token_id = ?, base_url = ?, key_enc = ?, updated_at = ?
			WHERE provider_id = ? AND user_id = ?`, b.TokenID, b.BaseURL, b.KeyEnc, t, b.ProviderID, b.UserID)
	}
	if isDuplicate(err) {
		return ErrDuplicate
	}
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	b.Username, b.UpdatedAt = username, t
	return nil
}

const newAPIBindingFrom = ` FROM newapi_bindings b
	JOIN providers p ON p.id = b.provider_id AND p.base_url = b.base_url
	JOIN users u ON u.id = b.user_id
	WHERE b.provider_id = ? AND p.vendor = ? AND u.account_type = ? AND u.disabled = 0`

// GetNewAPIBinding 用于实际转发，只允许当前启用的上游与员工。
func (s *Store) GetNewAPIBinding(ctx context.Context, providerID, userID int64) (*NewAPIBinding, error) {
	b := &NewAPIBinding{ProviderID: providerID, UserID: userID, Username: strconv.FormatInt(userID, 10)}
	err := s.db.QueryRowContext(ctx, `SELECT b.new_api_user_id, b.token_id, b.updated_at, b.base_url, b.key_enc`+
		newAPIBindingFrom+" AND b.user_id = ? AND p.enabled = 1", providerID, VendorNewAPI, AccountHuman, userID).
		Scan(&b.NewAPIUserID, &b.TokenID, &b.UpdatedAt, &b.BaseURL, &b.KeyEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return b, nil
}

// ListNewAPIBindings 管理员可以在上游启用前确认绑定。列表不读取密文。
func (s *Store) ListNewAPIBindings(ctx context.Context, providerID int64) ([]NewAPIBinding, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT b.user_id, b.new_api_user_id, b.token_id, b.updated_at, b.base_url`+
		newAPIBindingFrom+" ORDER BY b.user_id", providerID, VendorNewAPI, AccountHuman)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NewAPIBinding{}
	for rows.Next() {
		b := NewAPIBinding{ProviderID: providerID}
		if err := rows.Scan(&b.UserID, &b.NewAPIUserID, &b.TokenID, &b.UpdatedAt, &b.BaseURL); err != nil {
			return nil, err
		}
		b.Username = strconv.FormatInt(b.UserID, 10)
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) DeleteNewAPIBinding(ctx context.Context, providerID, userID int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM newapi_bindings WHERE provider_id = ? AND user_id = ?", providerID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// updateBindingOwner 仅在需要清理绑定时开启事务，停用、改址和密文删除一起提交。
func (s *Store) updateBindingOwner(ctx context.Context, update string, args []any, cleanup string, cleanupArgs ...any) error {
	var db execer = s.db
	var tx *sql.Tx
	if cleanup != "" {
		var err error
		tx, err = s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		db = tx
	}
	res, err := db.ExecContext(ctx, update, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if tx == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, cleanup, cleanupArgs...); err != nil {
		return err
	}
	return tx.Commit()
}
