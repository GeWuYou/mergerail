package updater

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// NormalizeStrategy validates and normalizes an update cutover strategy.
// Empty values default to StrategyBlueGreen.
func NormalizeStrategy(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", StrategyBlueGreen:
		return StrategyBlueGreen, nil
	case StrategyRecreate:
		return StrategyRecreate, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidStrategy, raw)
	}
}

func verifyUpdaterManifestImage(img ManifestImage) (ref, digest string, ok bool) {
	image := strings.TrimSpace(img.Image)
	dig := strings.TrimSpace(img.Digest)
	reference := strings.TrimSpace(img.Reference)
	if image == "" && dig == "" && reference == "" {
		return "", "", false
	}
	if image == "" || !digestRe.MatchString(dig) {
		return "", "", false
	}
	expectedRef := image + "@" + dig
	if reference == "" {
		reference = expectedRef
	}
	if reference != expectedRef {
		return "", "", false
	}
	return reference, dig, true
}

func deriveExecutorApplySelfURL(executorURL string) string {
	raw := strings.TrimSpace(executorURL)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	trimmedPath := strings.TrimRight(u.Path, "/")
	if strings.HasSuffix(trimmedPath, "/apply") {
		u.Path = strings.TrimSuffix(trimmedPath, "/apply") + "/apply-self"
	} else {
		u.Path = trimmedPath + "/apply-self"
	}
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

// ApplyUpdaterSelfUpdate verifies the upstream updater manifest entry and posts an HMAC-signed
// self-update request to the sidecar's /apply-self endpoint.
func (s *Service) ApplyUpdaterSelfUpdate(ctx context.Context, req ApplyUpdaterRequest) (OperationStatus, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	if s.opts.ExecutorMode == "disabled" || strings.TrimSpace(s.opts.ExecutorURL) == "" {
		return OperationStatus{}, ErrExecutorDisabled
	}
	applySelfURL := deriveExecutorApplySelfURL(s.opts.ExecutorURL)
	if applySelfURL == "" {
		return OperationStatus{}, ErrExecutorDisabled
	}

	info := s.GetInfo(ctx, 0)
	if s.opts.ExecutorMode == "sidecar" && !info.ExecutorSelfUpdateSupported {
		return OperationStatus{}, ErrExecutorSelfUpdateUnsupported
	}
	if !info.UpdaterManifestVerified || info.UpdaterImageRef == "" || info.UpdaterImageDigest == "" {
		return OperationStatus{}, ErrUpdaterManifestUnverified
	}
	targetVer := strings.TrimSpace(req.TargetVersion)
	if targetVer == "" {
		targetVer = info.LatestVersion
	}
	if NormalizeVersion(targetVer) != NormalizeVersion(info.LatestVersion) {
		return OperationStatus{}, fmt.Errorf("%w: got %q, latest verified is %q", ErrInvalidTarget, targetVer, info.LatestVersion)
	}
	curStatus := s.ReadStatus()
	if curStatus.State.IsInProgress() && time.Since(curStatus.UpdatedAt) < inProgressStaleWindow {
		return OperationStatus{}, ErrUpdateInProgress
	}

	now := time.Now().UTC()
	opID, err := newOpID()
	if err != nil {
		return OperationStatus{}, fmt.Errorf("generate updater self-update operation id: %w", err)
	}
	fromVer := strings.TrimSpace(info.ExecutorVersion)
	if fromVer == "" {
		fromVer = "unknown"
	}
	cleanup := s.resolveCleanupPolicy(req.CleanupOldArtifacts)
	status := OperationStatus{
		OperationID:   opID,
		State:         StatePulling,
		Progress:      20,
		FromVersion:   fromVer,
		TargetVersion: info.LatestVersion,
		Message:       fmt.Sprintf("Handed off updater sidecar self-update to %s", info.LatestTag),
		StartedAt:     &now,
		UpdatedAt:     now,
	}
	if err := s.WriteStatus(status); err != nil {
		s.opts.Logger.Warn("failed to persist updater self-update status", "error", err)
	}
	s.notifyStatusChanged()

	payload := ApplyPayload{
		OperationID:         opID,
		FromVersion:         fromVer,
		TargetVersion:       info.LatestVersion,
		TargetTag:           info.LatestTag,
		ImageRef:            info.UpdaterImageRef,
		ImageDigest:         info.UpdaterImageDigest,
		CleanupOldArtifacts: &cleanup,
	}
	if err := s.dispatchPayloadToURL(ctx, applySelfURL, payload); err != nil {
		if !errors.Is(err, ErrExecutorSelfUpdateUnsupported) {
			s.failOperation(&status, "Failed to hand off updater self-update to executor", err)
		}
		return OperationStatus{}, err
	}
	return status, nil
}
