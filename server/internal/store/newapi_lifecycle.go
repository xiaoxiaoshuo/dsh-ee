package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/hikariming/dsh-ee/server/internal/secret"
)

const (
	NewAPIProvision = "provisioning"
	NewAPIActive    = "active"
	NewAPIDisable   = "disabling"
	NewAPIDisabled  = "disabled"
)

// One row per owner also acts as a durable outbox. Identifiers used to prove
// ownership at New API must never be returned by the management endpoints.
type NewAPIJob struct {
	UserID       int64     `json:"user_id"`
	State        string    `json:"state"`
	Attempts     int       `json:"attempts"`
	LastError    string    `json:"last_error,omitempty"`
	ManualReview bool      `json:"manual_review,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
	ProviderID   int64     `json:"-"`
	RemoteID     int64     `json:"-"`
	BaseURL      string    `json:"-"`
	Marker       string    `json:"-"`
	PasswordEnc  []byte    `json:"-"`
	Lease        string    `json:"-"`
}

// EnqueueNewAPIProvision runs only after a successful employee sign-in. The
// lock order matches manual binding. Never adopt a pre-existing manual account.
func (s *Store) EnqueueNewAPIProvision(ctx context.Context, j NewAPIJob) (bool, error) {
	if j.UserID <= 0 || j.ProviderID <= 0 || len(j.Marker) != 20 || len(j.PasswordEnc) == 0 || len(j.PasswordEnc) > 4096 {
		return false, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM providers WHERE id=? AND vendor=? AND enabled=1 AND BINARY base_url=? FOR UPDATE", j.ProviderID, VendorNewAPI, j.BaseURL).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id=? AND account_type=? AND disabled=0 AND NOT EXISTS (
 SELECT 1 FROM user_roles ur JOIN roles r ON r.id=ur.role_id WHERE ur.user_id=users.id AND r.is_super=1) FOR UPDATE`, j.UserID, AccountHuman).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var taken bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM newapi_bindings WHERE provider_id=? AND user_id=?) OR
 EXISTS(SELECT 1 FROM newapi_lifecycle WHERE provider_id=? AND user_id=?)`, j.ProviderID, j.UserID, j.ProviderID, j.UserID).Scan(&taken)
	if err != nil || taken {
		return false, err
	}
	t := now()
	_, err = tx.ExecContext(ctx, `INSERT INTO newapi_lifecycle (provider_id,user_id,base_url,ownership_marker,password_enc,state,next_at,updated_at)
 VALUES (?,?,?,?,?,?,?,?)`, j.ProviderID, j.UserID, j.BaseURL, j.Marker, j.PasswordEnc, NewAPIProvision, t, t)
	if err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// The local disable, removal of the inference key and durable offboarding
// request commit together. An in-flight provision keeps its lease until it
// observes this transition or times out. It can no longer publish a key.
func enqueueNewAPIDisable(ctx context.Context, tx *sql.Tx, userID int64) error {
	t := now()
	_, err := tx.ExecContext(ctx, `UPDATE newapi_lifecycle SET state=?, password_enc=NULL, attempts=0,
 last_error='',next_at=?,updated_at=? WHERE user_id=? AND state IN (?,?)`, NewAPIDisable, t, t, userID, NewAPIProvision, NewAPIActive)
	return err
}

func (s *Store) disableNewAPIEmployee(ctx context.Context, query string, args []any, uid int64, casdoorOffboarding bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	// Also revoke long-lived EE credentials when a managed employee is
	// disabled by an administrator or directory sync before a Feishu callback.
	revoke := casdoorOffboarding
	if !revoke {
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM newapi_lifecycle WHERE user_id=?)
 OR EXISTS(SELECT 1 FROM newapi_bindings WHERE user_id=?)
 OR EXISTS(SELECT 1 FROM user_identities WHERE user_id=? AND provider='casdoor_feishu')`, uid, uid, uid).Scan(&revoke)
		if err != nil {
			return err
		}
	}
	if revoke {
		if err = revokeEmployeeCredentials(ctx, tx, uid); err != nil {
			return err
		}
	}
	if err = enqueueNewAPIDisable(ctx, tx, uid); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM newapi_bindings WHERE user_id=?", uid); err != nil {
		return err
	}
	return tx.Commit()
}

func claimBindingOwner(ctx context.Context, tx *sql.Tx, b *NewAPIBinding, lease string) error {
	if lease == "" {
		var owner, lastToken int64
		var state, reason, marker, currentLease string
		err := tx.QueryRowContext(ctx, `SELECT state,new_api_user_id,last_token_id,last_error,ownership_marker,lease_id
 FROM newapi_lifecycle WHERE provider_id=? AND user_id=? FOR UPDATE`, b.ProviderID, b.UserID).Scan(&state, &owner, &lastToken, &reason, &marker, &currentLease)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if currentLease != "" || b.VerifiedDisplayName == nil || (owner != 0 && owner != b.NewAPIUserID) {
			return ErrConflict
		}
		// A previously unbound, independently owned account may have the
		// employee's numeric username. Only an explicit, PAT-verified binding
		// can resolve this conflict. Never claim ownership of that account.
		if owner == 0 && (state == NewAPIDisabled || (state == NewAPIProvision && reason == "identity")) && *b.VerifiedDisplayName != marker {
			_, err = tx.ExecContext(ctx, "DELETE FROM newapi_lifecycle WHERE provider_id=? AND user_id=?", b.ProviderID, b.UserID)
			return err
		}
		if *b.VerifiedDisplayName != marker || (state != NewAPIActive && state != NewAPIDisabled && !(state == NewAPIProvision && reason == "identity")) ||
			(state == NewAPIDisabled && b.TokenID == lastToken) {
			return ErrConflict
		}
		_, err = tx.ExecContext(ctx, `UPDATE newapi_lifecycle SET state=?,new_api_user_id=?,last_token_id=?,password_enc=NULL,
 attempts=0,last_error='',updated_at=? WHERE provider_id=? AND user_id=?`, NewAPIActive, b.NewAPIUserID, b.TokenID, now(), b.ProviderID, b.UserID)
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE newapi_lifecycle SET state=?,new_api_user_id=?,last_token_id=?,password_enc=NULL,
 attempts=0,last_error='',lease_id='',lease_until=NULL,updated_at=?
 WHERE provider_id=? AND user_id=? AND lease_id=? AND state=? AND base_url=?`,
		NewAPIActive, b.NewAPIUserID, b.TokenID, now(), b.ProviderID, b.UserID, lease, NewAPIProvision, b.BaseURL)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}

func (s *Store) CompleteNewAPIProvision(ctx context.Context, job *NewAPIJob, b *NewAPIBinding) error {
	if job == nil || b == nil || job.Lease == "" || job.ProviderID != b.ProviderID || job.UserID != b.UserID || job.BaseURL != b.BaseURL {
		return ErrConflict
	}
	return s.saveNewAPIBinding(ctx, b, job.Lease)
}

// Claim at most one due job. The compare-and-swap prevents two EE nodes
// creating tokens concurrently. No database lock is held during HTTP calls.
func (s *Store) ClaimNewAPIJob(ctx context.Context, pid int64, base string) (*NewAPIJob, error) {
	j := &NewAPIJob{ProviderID: pid, BaseURL: base, Lease: secret.Token()}
	t := now()
	err := s.db.QueryRowContext(ctx, `SELECT j.user_id,j.state,j.ownership_marker,j.password_enc,j.new_api_user_id,j.attempts
 FROM newapi_lifecycle j WHERE j.provider_id=? AND j.base_url=? AND j.next_at<=?
 AND (j.lease_until IS NULL OR j.lease_until<=?)
 AND (j.state=? OR (j.state=? AND EXISTS(SELECT 1 FROM providers p WHERE p.id=j.provider_id AND p.enabled=1 AND p.vendor=? AND p.base_url=j.base_url)))
 ORDER BY j.state,j.next_at,j.user_id LIMIT 1`, pid, base, t, t, NewAPIDisable, NewAPIProvision, VendorNewAPI).
		Scan(&j.UserID, &j.State, &j.Marker, &j.PasswordEnc, &j.RemoteID, &j.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE newapi_lifecycle SET lease_id=?,lease_until=? WHERE provider_id=? AND user_id=? AND state=?
 AND ownership_marker=? AND attempts=? AND next_at<=? AND (lease_until IS NULL OR lease_until<=?)`,
		j.Lease, t.Add(2*time.Minute), pid, j.UserID, j.State, j.Marker, j.Attempts, t, t)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, nil
	}
	return j, nil
}

// An interrupted create may be committed after our first lookup. When the
// employee left before we had a verified ID, check again after the request
// and worker lease windows have elapsed, even if the first lookup was empty.
func (j *NewAPIJob) NeedsDisableRecheck() bool {
	return j.State == NewAPIDisable && j.RemoteID == 0 && j.Attempts == 0
}

// FinishNewAPIJob releases the lease after a failed attempt or a successful
// disable. If a concurrent departure superseded provisioning, dispatch that
// departure immediately, without inheriting the old attempt's backoff.
func (s *Store) FinishNewAPIJob(ctx context.Context, j *NewAPIJob, reason string, delay time.Duration) error {
	if j.Lease == "" || (reason == "" && j.State != NewAPIDisable) {
		return ErrConflict
	}
	next := j.State
	attempts := j.Attempts + 1
	if j.NeedsDisableRecheck() {
		delay = max(delay, 2*time.Minute)
	} else if reason == "" {
		next = NewAPIDisabled
		attempts = 0
	}
	t := now()
	res, err := s.db.ExecContext(ctx, `UPDATE newapi_lifecycle SET lease_id='',lease_until=NULL,attempts=?,last_error=?,next_at=?,updated_at=?,state=?
 WHERE provider_id=? AND user_id=? AND lease_id=? AND state=?`, attempts, reason, t.Add(delay), t, next, j.ProviderID, j.UserID, j.Lease, j.State)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		return nil
	}
	_, err = s.db.ExecContext(ctx, `UPDATE newapi_lifecycle SET lease_id='',lease_until=NULL WHERE provider_id=? AND user_id=? AND lease_id=? AND state=?`, j.ProviderID, j.UserID, j.Lease, NewAPIDisable)
	if err != nil {
		return err
	}
	return ErrConflict
}

func (s *Store) NewAPIProvisionPending(ctx context.Context, pid, uid int64) (bool, error) {
	var pending bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM newapi_lifecycle WHERE provider_id=? AND user_id=? AND state=?)", pid, uid, NewAPIProvision).Scan(&pending)
	return pending, err
}

func (s *Store) ListNewAPIJobs(ctx context.Context, pid int64) ([]NewAPIJob, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT user_id,state,attempts,last_error,updated_at,
 lease_id='' AND (state=? OR (state=? AND last_error='identity'))
 FROM newapi_lifecycle WHERE provider_id=? ORDER BY user_id`, NewAPIDisabled, NewAPIProvision, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []NewAPIJob{}
	for rows.Next() {
		var j NewAPIJob
		if err = rows.Scan(&j.UserID, &j.State, &j.Attempts, &j.LastError, &j.UpdatedAt, &j.ManualReview); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}
