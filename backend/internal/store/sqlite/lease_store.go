package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

var _ store.LeaseStore = (*Store)(nil)

// AcquireOrRenewLease atomically acquires or renews a single-writer leader lease.
// Leadership handover increments fencing_token monotonically; same-holder renewal preserves fencing_token.
func (s *Store) AcquireOrRenewLease(
	ctx context.Context,
	leaseKey, holderID string,
	ttl time.Duration,
	now time.Time,
) (domain.InstanceLease, bool, error) {
	key := strings.TrimSpace(leaseKey)
	holder := strings.TrimSpace(holderID)
	if key == "" || holder == "" {
		return domain.InstanceLease{}, false, errors.New("lease_key and holder_id are required")
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	expiresAt := now.Add(ttl)

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return domain.InstanceLease{}, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var curHolder, curExpStr, curUpdStr string
	var curToken int64
	err = tx.QueryRowContext(ctx, `
		SELECT holder_id, fencing_token, expires_at, updated_at
		FROM instance_leases
		WHERE lease_key = ?`, key).Scan(&curHolder, &curToken, &curExpStr, &curUpdStr)

	if errors.Is(err, sql.ErrNoRows) {
		lease := domain.InstanceLease{
			LeaseKey:     key,
			HolderID:     holder,
			FencingToken: 1,
			ExpiresAt:    expiresAt,
			UpdatedAt:    now,
		}
		if _, insErr := tx.ExecContext(ctx, `
			INSERT INTO instance_leases (lease_key, holder_id, fencing_token, expires_at, updated_at)
			VALUES (?, ?, ?, ?, ?)`,
			lease.LeaseKey, lease.HolderID, lease.FencingToken, formatTime(lease.ExpiresAt), formatTime(lease.UpdatedAt),
		); insErr != nil {
			return domain.InstanceLease{}, false, insErr
		}
		if err := tx.Commit(); err != nil {
			return domain.InstanceLease{}, false, err
		}
		return lease, true, nil
	}
	if err != nil {
		return domain.InstanceLease{}, false, err
	}

	curExp := parseTime(curExpStr)
	curUpd := parseTime(curUpdStr)
	if curHolder != holder && curExp.After(now) {
		return domain.InstanceLease{
			LeaseKey:     key,
			HolderID:     curHolder,
			FencingToken: curToken,
			ExpiresAt:    curExp,
			UpdatedAt:    curUpd,
		}, false, nil
	}

	nextToken := curToken
	if curHolder != holder {
		nextToken = curToken + 1
	}
	lease := domain.InstanceLease{
		LeaseKey:     key,
		HolderID:     holder,
		FencingToken: nextToken,
		ExpiresAt:    expiresAt,
		UpdatedAt:    now,
	}
	if _, updErr := tx.ExecContext(ctx, `
		UPDATE instance_leases
		SET holder_id = ?, fencing_token = ?, expires_at = ?, updated_at = ?
		WHERE lease_key = ?`,
		lease.HolderID, lease.FencingToken, formatTime(lease.ExpiresAt), formatTime(lease.UpdatedAt), lease.LeaseKey,
	); updErr != nil {
		return domain.InstanceLease{}, false, updErr
	}
	if err := tx.Commit(); err != nil {
		return domain.InstanceLease{}, false, err
	}
	return lease, true, nil
}

// ReleaseLease releases leaseKey when currently held by holderID by expiring it immediately
// while preserving the monotonic fencing_token for the next acquirer.
func (s *Store) ReleaseLease(ctx context.Context, leaseKey, holderID string) error {
	now := time.Now().UTC()
	expired := now.Add(-time.Second)
	_, err := s.writeDB.ExecContext(ctx, `
		UPDATE instance_leases
		SET expires_at = ?, updated_at = ?
		WHERE lease_key = ? AND holder_id = ?`,
		formatTime(expired), formatTime(now), strings.TrimSpace(leaseKey), strings.TrimSpace(holderID),
	)
	return err
}

// GetLease reads the current lease record for leaseKey, or nil when absent.
func (s *Store) GetLease(ctx context.Context, leaseKey string) (*domain.InstanceLease, error) {
	var l domain.InstanceLease
	var expStr, updStr string
	err := s.readDB.QueryRowContext(ctx, `
		SELECT lease_key, holder_id, fencing_token, expires_at, updated_at
		FROM instance_leases
		WHERE lease_key = ?`, strings.TrimSpace(leaseKey)).Scan(&l.LeaseKey, &l.HolderID, &l.FencingToken, &expStr, &updStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l.ExpiresAt = parseTime(expStr)
	l.UpdatedAt = parseTime(updStr)
	return &l, nil
}

// CheckLeaseFencing verifies that holderID still holds leaseKey with exact fencingToken and unexpired TTL.
func (s *Store) CheckLeaseFencing(ctx context.Context, leaseKey, holderID string, fencingToken int64, now time.Time) (bool, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	lease, err := s.GetLease(ctx, leaseKey)
	if err != nil || lease == nil {
		return false, err
	}
	return lease.HolderID == strings.TrimSpace(holderID) &&
		lease.FencingToken == fencingToken &&
		lease.ExpiresAt.After(now.UTC()), nil
}
