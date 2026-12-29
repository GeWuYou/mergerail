package domain

import (
	"errors"
	"fmt"
	"time"
)

// Sentinel domain errors shared across storage, scheduler, and API layers.
var (
	ErrNotFound            = errors.New("not found")
	ErrVersionConflict     = errors.New("version conflict")
	ErrInvalidPolicy       = errors.New("invalid policy")
	ErrMergeConflict       = errors.New("merge conflict")
	ErrPermissionDenied    = errors.New("permission denied")
	ErrProtectionBlocked   = errors.New("branch protection blocked merge")
	ErrMergeOutcomeUnknown = errors.New("merge outcome unknown")
	ErrHeadDrift           = errors.New("pull request head sha drifted")
	ErrActiveHeadExists    = errors.New("active head already exists for repository branch")
	ErrAlreadyQueued       = errors.New("pull request is already in the merge queue")
	ErrPRNotOpen           = errors.New("pull request is not open")
	ErrUnauthorized        = errors.New("unauthorized")
	ErrForbidden           = errors.New("forbidden")
	ErrTokenReused         = errors.New("refresh token reuse detected")
	ErrLastAdmin           = errors.New("cannot disable or demote the last active administrator")
	ErrRateLimited         = errors.New("forge rate limit exceeded")
	ErrUpstreamUnavailable = errors.New("upstream service unavailable")
	ErrUpstreamTimeout     = errors.New("upstream request timed out")
	ErrServiceUnavailable  = errors.New("service unavailable")
)

// RateLimitError is a typed transient rate-limit error returned by Forge adapters
// on HTTP 429 and GitHub 403 primary/secondary rate-limit responses.
// It matches both ErrRateLimited and ErrUpstreamUnavailable via errors.Is.
type RateLimitError struct {
	Provider   string
	StatusCode int
	RetryAfter time.Duration
	Message    string
}

// Error formats the rate-limit failure with provider and retry hint.
func (e *RateLimitError) Error() string {
	if e == nil {
		return ErrRateLimited.Error()
	}
	if e.RetryAfter > 0 {
		return fmt.Sprintf("%s rate limited (HTTP %d, retry after %s): %s", e.Provider, e.StatusCode, e.RetryAfter.Round(time.Second), e.Message)
	}
	return fmt.Sprintf("%s rate limited (HTTP %d): %s", e.Provider, e.StatusCode, e.Message)
}

// Unwrap exposes both ErrRateLimited and ErrUpstreamUnavailable so callers and HTTP middleware
// classify rate limits as transient upstream throttling rather than permanent permission failures.
func (e *RateLimitError) Unwrap() []error {
	return []error{ErrRateLimited, ErrUpstreamUnavailable}
}
