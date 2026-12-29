package realtime

import (
	"context"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

var _ store.LeaseStore = (*observedStore)(nil)

func (s *observedStore) AcquireOrRenewLease(ctx context.Context, leaseKey, holderID string, ttl time.Duration, now time.Time) (domain.InstanceLease, bool, error) {
	if ls, ok := s.Store.(store.LeaseStore); ok {
		return ls.AcquireOrRenewLease(ctx, leaseKey, holderID, ttl, now)
	}
	return domain.InstanceLease{
		LeaseKey:     leaseKey,
		HolderID:     holderID,
		FencingToken: 1,
		ExpiresAt:    now.Add(ttl),
		UpdatedAt:    now,
	}, true, nil
}

func (s *observedStore) ReleaseLease(ctx context.Context, leaseKey, holderID string) error {
	if ls, ok := s.Store.(store.LeaseStore); ok {
		return ls.ReleaseLease(ctx, leaseKey, holderID)
	}
	return nil
}

func (s *observedStore) GetLease(ctx context.Context, leaseKey string) (*domain.InstanceLease, error) {
	if ls, ok := s.Store.(store.LeaseStore); ok {
		return ls.GetLease(ctx, leaseKey)
	}
	return nil, nil
}

func (s *observedStore) CheckLeaseFencing(ctx context.Context, leaseKey, holderID string, fencingToken int64, now time.Time) (bool, error) {
	if ls, ok := s.Store.(store.LeaseStore); ok {
		return ls.CheckLeaseFencing(ctx, leaseKey, holderID, fencingToken, now)
	}
	return true, nil
}
