package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// One DSH-EE installation corresponds to one company. Keep answers and department
// choices under a single revision, never in a particular employee's local storage.
type HomeProfile struct {
	Version     int      `json:"version"`
	Departments []string `json:"departments"`
	Answers     [15]int  `json:"answers"`
}

const homeProfileKey = "dsh_home_profile"

// HomeMemberDepartments projects only names from the same active people
// shown in the member directory. No account records reach the home client.
func (s *Store) HomeMemberDepartments(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT TRIM(department) AS dept FROM users WHERE disabled = 0 AND account_type = 'human' AND TRIM(department) <> '' ORDER BY dept")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func (s *Store) HomeProfile(ctx context.Context) (HomeProfile, error) {
	var h HomeProfile
	_, err := s.GetSettingJSON(ctx, homeProfileKey, &h)
	return h, err
}

// SaveHomeProfile rejects a stale diagnosis or simultaneous department edit,
// including across multiple API servers. A failed update leaves Q8 unchanged.
func (s *Store) SaveHomeProfile(ctx context.Context, next HomeProfile, userID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings (name,value,updated_by,updated_at) VALUES (?, '{}', ?, ?)
 ON DUPLICATE KEY UPDATE name=name`, homeProfileKey, userID, now()); err != nil {
		return err
	}
	var raw string
	if err = tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE name=? FOR UPDATE", homeProfileKey).Scan(&raw); err != nil {
		return err
	}
	var prev HomeProfile
	if err = json.Unmarshal([]byte(raw), &prev); err != nil {
		return err
	}
	if next.Version != prev.Version+1 {
		return ErrConflict
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE settings SET value=?, updated_by=?, updated_at=? WHERE name=?", string(data), userID, now(), homeProfileKey)
	if err != nil {
		return err
	}
	return tx.Commit()
}

type HomeReferral struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"-"`
	RequestID  string    `json:"-"`
	CRMAssetID int64     `json:"-"`
	BaseID     int64     `json:"-"`
	Question   string    `json:"question"`
	CreatedAt  time.Time `json:"created_at"`
}

// A single row backs both the CRM inbox and the selected knowledge base's gap.
// No partial success, duplicate CRM writes or artificial search history.
func (s *Store) CreateHomeReferral(ctx context.Context, q HomeReferral) (int64, error) {
	if q.UserID <= 0 || (q.CRMAssetID <= 0 && q.BaseID <= 0) {
		return 0, errors.New("missing referral destination")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO dsh_home_referrals(user_id,request_id,crm_asset_id,base_id,question,created_at)
 VALUES (?,?,?,?,?,?) ON DUPLICATE KEY UPDATE id=id`, q.UserID, q.RequestID, q.CRMAssetID, q.BaseID, q.Question, now())
	if err != nil {
		return 0, err
	}
	var old HomeReferral
	err = s.db.QueryRowContext(ctx, "SELECT id,crm_asset_id,base_id,question FROM dsh_home_referrals WHERE user_id=? AND request_id=?", q.UserID, q.RequestID).Scan(&old.ID, &old.CRMAssetID, &old.BaseID, &old.Question)
	if err != nil {
		return 0, err
	}
	if old.CRMAssetID != q.CRMAssetID || old.BaseID != q.BaseID || old.Question != q.Question {
		return 0, ErrConflict
	}
	return old.ID, nil
}

func (s *Store) HomeUnread(ctx context.Context, assetID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM dsh_home_referrals WHERE crm_asset_id=? AND crm_asset_id>0 AND read_at IS NULL", assetID).Scan(&n)
	return n, err
}

func (s *Store) HomeInbox(ctx context.Context, assetID int64) ([]HomeReferral, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,question,created_at,user_id FROM dsh_home_referrals
 WHERE crm_asset_id=? AND crm_asset_id>0 AND read_at IS NULL ORDER BY id DESC LIMIT 20`, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []HomeReferral{}
	for rows.Next() {
		var item HomeReferral
		if err := rows.Scan(&item.ID, &item.Question, &item.CreatedAt, &item.UserID); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) ReadHomeReferral(ctx context.Context, assetID, id int64) error {
	res, err := s.db.ExecContext(ctx, "UPDATE dsh_home_referrals SET read_at=? WHERE id=? AND crm_asset_id=? AND crm_asset_id>0 AND read_at IS NULL", now(), id, assetID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) HomeGaps(ctx context.Context, bases []int64, since time.Time) ([]HomeReferral, error) {
	if len(bases) == 0 {
		return nil, nil
	}
	args := []any{since}
	for _, id := range bases {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT base_id,user_id,question,created_at FROM dsh_home_referrals
 WHERE created_at>=? AND base_id>0 AND base_id IN (`+placeholders(len(bases))+`) ORDER BY created_at DESC LIMIT 5000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []HomeReferral
	for rows.Next() {
		var item HomeReferral
		if err := rows.Scan(&item.BaseID, &item.UserID, &item.Question, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
