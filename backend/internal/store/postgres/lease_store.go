package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

// AcquireOrRenewLease atomically acquires or renews a single-writer HA lease using row-level FOR UPDATE locking.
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

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.InstanceLease{}, false, err
	}
	defer func() { _ = tx.Rollback() }()

	// Ensure a row exists without overwriting an active lease, then lock it exclusively.
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO instance_leases (lease_key, holder_id, fencing_token, expires_at, updated_at)
		VALUES ($1, $2, 1, $3, $4)
		ON CONFLICT (lease_key) DO NOTHING`,
		key, holder, formatTime(expiresAt), formatTime(now),
	); err != nil {
		return domain.InstanceLease{}, false, err
	}

	var curHolder, curExpStr, curUpdStr string
	var curToken int64
	if err := tx.QueryRowContext(ctx, `
		SELECT holder_id, fencing_token, expires_at, updated_at
		FROM instance_leases
		WHERE lease_key = $1
		FOR UPDATE`, key).Scan(&curHolder, &curToken, &curExpStr, &curUpdStr); err != nil {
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
	if _, err := tx.ExecContext(ctx, `
		UPDATE instance_leases
		SET holder_id = $1, fencing_token = $2, expires_at = $3, updated_at = $4
		WHERE lease_key = $5`,
		lease.HolderID, lease.FencingToken, formatTime(lease.ExpiresAt), formatTime(lease.UpdatedAt), lease.LeaseKey,
	); err != nil {
		return domain.InstanceLease{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return domain.InstanceLease{}, false, err
	}
	return lease, true, nil
}

// ReleaseLease expires leaseKey immediately if held by holderID while preserving fencing_token.
func (s *Store) ReleaseLease(ctx context.Context, leaseKey, holderID string) error {
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
		UPDATE instance_leases
		SET expires_at = $1, updated_at = $2
		WHERE lease_key = $3 AND holder_id = $4`,
		formatTime(now.Add(-time.Second)), formatTime(now), strings.TrimSpace(leaseKey), strings.TrimSpace(holderID),
	)
	return err
}

// GetLease fetches the current lease row for leaseKey.
func (s *Store) GetLease(ctx context.Context, leaseKey string) (*domain.InstanceLease, error) {
	var l domain.InstanceLease
	var expStr, updStr string
	err := s.db.QueryRowContext(ctx, `
		SELECT lease_key, holder_id, fencing_token, expires_at, updated_at
		FROM instance_leases
		WHERE lease_key = $1`, strings.TrimSpace(leaseKey)).Scan(&l.LeaseKey, &l.HolderID, &l.FencingToken, &expStr, &updStr)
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

// CheckLeaseFencing verifies that holderID still holds leaseKey with fencingToken and unexpired TTL.
func (s *Store) CheckLeaseFencing(ctx context.Context, leaseKey, holderID string, fencingToken int64, now time.Time) (bool, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	l, err := s.GetLease(ctx, leaseKey)
	if err != nil || l == nil {
		return false, err
	}
	return l.HolderID == strings.TrimSpace(holderID) &&
		l.FencingToken == fencingToken &&
		l.ExpiresAt.After(now.UTC()), nil
}
