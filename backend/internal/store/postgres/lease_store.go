package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

// AcquireOrRenewLease atomically acquires or renews a single-writer HA lease using row-level
// FOR UPDATE locking and PostgreSQL server NOW() so multi-replica clock skew cannot cause split-brain.
func (s *Store) AcquireOrRenewLease(
	ctx context.Context,
	leaseKey, holderID string,
	ttl time.Duration,
	_ time.Time,
) (domain.InstanceLease, bool, error) {
	key := strings.TrimSpace(leaseKey)
	holder := strings.TrimSpace(holderID)
	if key == "" || holder == "" {
		return domain.InstanceLease{}, false, errors.New("lease_key and holder_id are required")
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.InstanceLease{}, false, err
	}
	defer func() { _ = tx.Rollback() }()

	// Ensure a row exists without overwriting an active lease, then lock it exclusively.
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO instance_leases (lease_key, holder_id, fencing_token, expires_at, updated_at)
		VALUES (
			$1,
			$2,
			1,
			to_char((NOW() + ($3::bigint * INTERVAL '1 microsecond')) AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"000Z"'),
			to_char(NOW() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"000Z"')
		)
		ON CONFLICT (lease_key) DO NOTHING`,
		key, holder, ttl.Microseconds(),
	); err != nil {
		return domain.InstanceLease{}, false, err
	}

	var curHolder, curExpStr, curUpdStr string
	var curToken int64
	var dbNow time.Time
	if err := tx.QueryRowContext(ctx, `
		SELECT holder_id, fencing_token, expires_at, updated_at, NOW()
		FROM instance_leases
		WHERE lease_key = $1
		FOR UPDATE`, key).Scan(&curHolder, &curToken, &curExpStr, &curUpdStr, &dbNow); err != nil {
		return domain.InstanceLease{}, false, err
	}

	now := dbNow.UTC()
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
	expiresAt := now.Add(ttl)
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

// ReleaseLease expires leaseKey immediately using PostgreSQL server NOW() if held by holderID
// while preserving fencing_token.
func (s *Store) ReleaseLease(ctx context.Context, leaseKey, holderID string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE instance_leases
		SET expires_at = to_char((NOW() - INTERVAL '1 second') AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"000Z"'),
		    updated_at = to_char(NOW() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"000Z"')
		WHERE lease_key = $1 AND holder_id = $2`,
		strings.TrimSpace(leaseKey), strings.TrimSpace(holderID),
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

// CheckLeaseFencing verifies against PostgreSQL server NOW() that holderID still holds leaseKey
// with exact fencingToken and unexpired TTL.
func (s *Store) CheckLeaseFencing(ctx context.Context, leaseKey, holderID string, fencingToken int64, _ time.Time) (bool, error) {
	var curHolder, expStr string
	var curToken int64
	var dbNow time.Time
	err := s.db.QueryRowContext(ctx, `
		SELECT holder_id, fencing_token, expires_at, NOW()
		FROM instance_leases
		WHERE lease_key = $1`, strings.TrimSpace(leaseKey)).Scan(&curHolder, &curToken, &expStr, &dbNow)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return curHolder == strings.TrimSpace(holderID) &&
		curToken == fencingToken &&
		parseTime(expStr).After(dbNow.UTC()), nil
}
