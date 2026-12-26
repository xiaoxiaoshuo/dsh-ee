package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func setupManaged(t *testing.T) (*Store, NewAPIJob, *NewAPIBinding) {
	t.Helper()
	s := openTokenTestStore(t)
	u := tokenTestUser(t, s, false)
	p := newAPIProvider(t, s, "managed", VendorNewAPI, 1)
	j := NewAPIJob{UserID: u.ID, ProviderID: p.ID, BaseURL: p.BaseURL, Marker: "ee123456789012345678", PasswordEnc: []byte("sealed machine password")}
	b := &NewAPIBinding{ProviderID: p.ID, UserID: u.ID, BaseURL: p.BaseURL, NewAPIUserID: 49, TokenID: 35, KeyEnc: []byte("sealed model key")}
	return s, j, b
}

func TestNewAPIDurableEnrollment(t *testing.T) {
	ctx := t.Context()
	s, j, b := setupManaged(t)
	bad := j
	bad.BaseURL = strings.ToLower(j.BaseURL)
	if queued, err := s.EnqueueNewAPIProvision(ctx, bad); err != nil || queued {
		t.Fatalf("changed path accepted: %v %v", queued, err)
	}
	for i := range 2 {
		if queued, err := s.EnqueueNewAPIProvision(ctx, j); err != nil || queued != (i == 0) {
			t.Fatalf("login %d: %v %v", i, queued, err)
		}
	}
	if err := s.DeleteProvider(ctx, j.ProviderID); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete live provider: %v", err)
	}
	if err := s.PutNewAPIBinding(ctx, b); !errors.Is(err, ErrConflict) {
		t.Fatalf("manual takeover: %v", err)
	}
	type result struct {
		job *NewAPIJob
		err error
	}
	c := make(chan result, 6)
	for range cap(c) {
		go func() { claimed, err := s.ClaimNewAPIJob(ctx, j.ProviderID, j.BaseURL); c <- result{claimed, err} }()
	}
	var first *NewAPIJob
	for range cap(c) {
		r := <-c
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.job != nil {
			if first != nil {
				t.Fatal("two workers acquired the same lease")
			}
			first = r.job
		}
	}
	if first == nil || first.Marker != j.Marker || first.Lease == "" {
		t.Fatal("missing claim")
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE newapi_lifecycle SET lease_until=? WHERE user_id=?", now().Add(-time.Hour), j.UserID); err != nil {
		t.Fatal(err)
	}
	claim := func(want bool) *NewAPIJob {
		t.Helper()
		got, err := s.ClaimNewAPIJob(ctx, j.ProviderID, j.BaseURL)
		if err != nil || (got != nil) != want {
			t.Fatalf("expected job %v, error %v", want, err)
		}
		return got
	}
	retry := claim(true)
	if retry.Lease == first.Lease || retry.Marker != first.Marker || string(retry.PasswordEnc) != string(j.PasswordEnc) {
		t.Fatal("restart did not recover the original account")
	}
	if err := s.CompleteNewAPIProvision(ctx, first, b); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale lease published a key: %v", err)
	}
	if err := s.FinishNewAPIJob(ctx, retry, "rate_limit", 20*time.Minute); err != nil {
		t.Fatal(err)
	}
	claim(false)
	if _, err := s.db.ExecContext(ctx, "UPDATE newapi_lifecycle SET next_at=? WHERE user_id=?", now().Add(-time.Minute), j.UserID); err != nil {
		t.Fatal(err)
	}
	retry = claim(true)
	if retry.Attempts != 1 {
		t.Fatal("lost retry state")
	}
	if err := s.CompleteNewAPIProvision(ctx, retry, b); err != nil {
		t.Fatal(err)
	}
	var erased bool
	if err := s.db.QueryRowContext(ctx, "SELECT password_enc IS NULL FROM newapi_lifecycle WHERE user_id=?", j.UserID).Scan(&erased); err != nil || !erased {
		t.Fatalf("bootstrap password retained: %v", err)
	}
	if queued, err := s.EnqueueNewAPIProvision(ctx, j); err != nil || queued {
		t.Fatalf("repeat login: %v %v", queued, err)
	}
	if err := s.DeleteNewAPIBinding(ctx, j.ProviderID, j.UserID); err != nil {
		t.Fatal(err)
	}
	if queued, err := s.EnqueueNewAPIProvision(ctx, j); err != nil || queued {
		t.Fatalf("local unbind undone: %v %v", queued, err)
	}
	off := false
	if err := s.UpdateProvider(ctx, j.ProviderID, ProviderPatch{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	disabled := true
	if err := s.UpdateUser(ctx, j.UserID, UserPatch{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	d := claim(true)
	if d.State != NewAPIDisable || d.RemoteID != b.NewAPIUserID || d.Marker != j.Marker || len(d.PasswordEnc) != 0 {
		t.Fatal("lost employee ownership")
	}
	if err := s.FinishNewAPIJob(ctx, d, "verification", 0); err != nil {
		t.Fatal(err)
	}
	d = claim(true)
	if d.Attempts != 1 || d.State != NewAPIDisable {
		t.Fatal("failed disable marked successful")
	}
	if err := s.FinishNewAPIJob(ctx, d, "", 0); err != nil {
		t.Fatal(err)
	}
	claim(false)
	if err := s.DeleteProvider(ctx, j.ProviderID); err != nil {
		t.Fatal(err)
	}
}

func TestNewAPIDepartureDuringProvision(t *testing.T) {
	ctx := t.Context()
	s, j, b := setupManaged(t)
	if ok, err := s.EnqueueNewAPIProvision(ctx, j); err != nil || !ok {
		t.Fatal("enqueue", err)
	}
	pending, err := s.ClaimNewAPIJob(ctx, j.ProviderID, j.BaseURL)
	if err != nil || pending == nil {
		t.Fatal("claim", err)
	}
	disabled := true
	if err := s.UpdateUser(ctx, j.UserID, UserPatch{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if d, err := s.ClaimNewAPIJob(ctx, j.ProviderID, j.BaseURL); err != nil || d != nil {
		t.Fatal("offboarding raced the account creation", err)
	}
	disabled = false
	if err := s.UpdateUser(ctx, j.UserID, UserPatch{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteNewAPIProvision(ctx, pending, b); !errors.Is(err, ErrConflict) {
		t.Fatalf("late key published: %v", err)
	}
	if err := s.FinishNewAPIJob(ctx, pending, "upstream", time.Hour); !errors.Is(err, ErrConflict) {
		t.Fatalf("late worker: %v", err)
	}
	d, err := s.ClaimNewAPIJob(ctx, j.ProviderID, j.BaseURL)
	if err != nil || d == nil || d.State != NewAPIDisable || d.RemoteID != 0 || d.Marker != j.Marker || len(d.PasswordEnc) != 0 {
		t.Fatal("offboarding delayed or wrong target", err)
	}
	if err := s.FinishNewAPIJob(ctx, d, "", 0); err != nil {
		t.Fatal(err)
	}
	if next, err := s.ClaimNewAPIJob(ctx, j.ProviderID, j.BaseURL); err != nil || next != nil {
		t.Fatal("disable confirmation missing grace period", err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE newapi_lifecycle SET next_at=? WHERE user_id=?", now().Add(-time.Minute), j.UserID); err != nil {
		t.Fatal(err)
	}
	recheck, err := s.ClaimNewAPIJob(ctx, j.ProviderID, j.BaseURL)
	if err != nil || recheck == nil || recheck.State != NewAPIDisable || recheck.Attempts != 1 || recheck.Marker != j.Marker {
		t.Fatal("missing delayed offboarding confirmation", err)
	}
	if err := s.FinishNewAPIJob(ctx, recheck, "", 0); err != nil {
		t.Fatal(err)
	}
	if queued, err := s.EnqueueNewAPIProvision(ctx, j); err != nil || queued {
		t.Fatalf("unexpected reactivation: %v %v", queued, err)
	}
	if _, err := s.GetNewAPIBinding(ctx, j.ProviderID, j.UserID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("late key survived: %v", err)
	}
}

func TestNewAPIManualAccountNotAdopted(t *testing.T) {
	ctx := t.Context()
	s, j, b := setupManaged(t)
	if err := s.PutNewAPIBinding(ctx, b); err != nil {
		t.Fatal(err)
	}
	if queued, err := s.EnqueueNewAPIProvision(ctx, j); err != nil || queued {
		t.Fatalf("adopted manual account: %v %v", queued, err)
	}
	disabled := true
	if err := s.UpdateUser(ctx, j.UserID, UserPatch{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if jobs, err := s.ListNewAPIJobs(ctx, j.ProviderID); err != nil || len(jobs) != 0 {
		t.Fatalf("manual account queued for offboarding: %v", err)
	}
}

func TestNewAPIJobRedaction(t *testing.T) {
	raw, err := json.Marshal(NewAPIJob{UserID: 2, RemoteID: 4, ProviderID: 3, BaseURL: "private", Marker: "marker", PasswordEnc: []byte("cipher"), Lease: "secret"})
	if err != nil || !jsonEqual(t, raw, []byte(`{"user_id":2,"state":"","attempts":0,"updated_at":"0001-01-01T00:00:00Z"}`)) {
		t.Fatalf("job contains non-public fields: %v", err)
	}
}

func TestNewAPIManualReviewAndRehire(t *testing.T) {
	ctx := t.Context()
	s, j, b := setupManaged(t)
	claim := func() *NewAPIJob {
		t.Helper()
		p, err := s.ClaimNewAPIJob(ctx, j.ProviderID, j.BaseURL)
		if err != nil || p == nil {
			t.Fatal("missing job", err)
		}
		return p
	}
	if ok, err := s.EnqueueNewAPIProvision(ctx, j); !ok || err != nil {
		t.Fatal("enqueue", err)
	}
	if err := s.FinishNewAPIJob(ctx, claim(), "identity", time.Hour); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.ListNewAPIJobs(ctx, j.ProviderID)
	if err != nil || len(jobs) != 1 || !jobs[0].ManualReview {
		t.Fatal("no manual resolution", err)
	}
	if err := s.PutNewAPIBinding(ctx, b); !errors.Is(err, ErrConflict) {
		t.Fatalf("missing verified profile: %v", err)
	}
	external := "external"
	b.VerifiedDisplayName = &external
	if err := s.PutNewAPIBinding(ctx, b); err != nil {
		t.Fatal(err)
	}
	if jobs, err = s.ListNewAPIJobs(ctx, j.ProviderID); err != nil || len(jobs) != 0 {
		t.Fatal("should not manage manually verified independent accounts", err)
	}
	if err := s.DeleteNewAPIBinding(ctx, j.ProviderID, j.UserID); err != nil {
		t.Fatal(err)
	}
	j.Marker = "ee987654321098765432"
	if ok, err := s.EnqueueNewAPIProvision(ctx, j); !ok || err != nil {
		t.Fatal("re-enqueue", err)
	}
	b.VerifiedDisplayName = nil
	if err := s.CompleteNewAPIProvision(ctx, claim(), b); err != nil {
		t.Fatal(err)
	}
	disabled := true
	if err := s.UpdateUser(ctx, j.UserID, UserPatch{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishNewAPIJob(ctx, claim(), "", 0); err != nil {
		t.Fatal(err)
	}
	disabled = false
	if err := s.UpdateUser(ctx, j.UserID, UserPatch{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if queued, err := s.EnqueueNewAPIProvision(ctx, j); err != nil || queued {
		t.Fatal("auto reactivation", err)
	}
	b.VerifiedDisplayName = &j.Marker
	if err := s.PutNewAPIBinding(ctx, b); !errors.Is(err, ErrConflict) {
		t.Fatalf("reactivated old token: %v", err)
	}
	b.TokenID++
	b.VerifiedDisplayName = &external
	if err := s.PutNewAPIBinding(ctx, b); !errors.Is(err, ErrConflict) {
		t.Fatalf("rehire with wrong marker: %v", err)
	}
	b.VerifiedDisplayName = &j.Marker
	if err := s.PutNewAPIBinding(ctx, b); err != nil {
		t.Fatal(err)
	}
	jobs, err = s.ListNewAPIJobs(ctx, j.ProviderID)
	if err != nil || len(jobs) != 1 || jobs[0].ManualReview || jobs[0].State != NewAPIActive {
		t.Fatal("rehire lost management", err)
	}
}
