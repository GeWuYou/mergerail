package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/businessid"
	"github.com/GeWuYou/mergerail/internal/domain"
)

func normalizeSessionKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "cli":
		return "cli"
	case "mcp":
		return "mcp"
	default:
		return "web"
	}
}

// CreateAuthSession inserts one refresh-token session row.
func (s *Store) CreateAuthSession(ctx context.Context, sess domain.AuthSession) (domain.AuthSession, error) {
	now := time.Now().UTC()
	if strings.TrimSpace(sess.ID) == "" {
		id, err := businessid.New()
		if err != nil {
			return domain.AuthSession{}, err
		}
		sess.ID = id
	}
	if sess.CreatedAt.IsZero() {
		sess.CreatedAt = now
	}
	sess.SessionKind = normalizeSessionKind(sess.SessionKind)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO auth_sessions (id, family_id, user_id, token_hash, rotated_from_id, consumed_at, revoked_at, expires_at, user_agent, ip, created_at, session_kind, client_name, role_cap, scopes_json, allowed_repos_json)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		sess.ID, sess.FamilyID, sess.UserID, sess.TokenHash, sess.RotatedFromID,
		formatOptionalTime(sess.ConsumedAt), formatOptionalTime(sess.RevokedAt), formatTime(sess.ExpiresAt),
		sess.UserAgent, sess.IP, formatTime(sess.CreatedAt), sess.SessionKind, sess.ClientName, sess.RoleCap,
		marshalJSONString(sess.Scopes, "[]"), marshalJSONString(sess.AllowedRepos, "[]"))
	if err != nil {
		return domain.AuthSession{}, err
	}
	if sess.AllowedRepos == nil {
		sess.AllowedRepos = []string{}
	}
	return sess, nil
}

func scanAuthSession(scanner interface{ Scan(...any) error }) (domain.AuthSession, error) {
	var sess domain.AuthSession
	var consumed, revoked, expires, created, scopesRaw, reposRaw string
	err := scanner.Scan(
		&sess.ID, &sess.FamilyID, &sess.UserID, &sess.TokenHash, &sess.RotatedFromID,
		&consumed, &revoked, &expires, &sess.UserAgent, &sess.IP, &created,
		&sess.SessionKind, &sess.ClientName, &sess.RoleCap, &scopesRaw, &reposRaw,
	)
	if err != nil {
		return domain.AuthSession{}, err
	}
	sess.SessionKind = normalizeSessionKind(sess.SessionKind)
	sess.ConsumedAt = parseOptionalTime(consumed)
	sess.RevokedAt = parseOptionalTime(revoked)
	sess.ExpiresAt = parseTime(expires)
	sess.CreatedAt = parseTime(created)
	sess.Scopes = unmarshalStringSlice(scopesRaw)
	sess.AllowedRepos = unmarshalStringSlice(reposRaw)
	return sess, nil
}

// FindAuthSessionByTokenHash fetches a session by SHA-256 token hash.
func (s *Store) FindAuthSessionByTokenHash(ctx context.Context, tokenHash string) (*domain.AuthSession, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, family_id, user_id, token_hash, rotated_from_id, consumed_at, revoked_at, expires_at, user_agent, ip, created_at, session_kind, client_name, role_cap, scopes_json, allowed_repos_json
		FROM auth_sessions WHERE token_hash = $1`, tokenHash)
	sess, err := scanAuthSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

// GetAuthSessionFamilyStatus inspects whether familyID currently has an active unrevoked token.
func (s *Store) GetAuthSessionFamilyStatus(ctx context.Context, familyID string) (*domain.AuthSessionFamilyStatus, error) {
	familyID = strings.TrimSpace(familyID)
	if familyID == "" {
		return &domain.AuthSessionFamilyStatus{Active: false}, nil
	}
	nowStr := formatTime(time.Now().UTC())
	var st domain.AuthSessionFamilyStatus
	var scopesRaw, allowedReposRaw string
	err := s.db.QueryRowContext(ctx, `
		SELECT family_id, user_id, session_kind, client_name, role_cap, scopes_json, allowed_repos_json
		FROM auth_sessions
		WHERE family_id = $1 AND consumed_at = '' AND revoked_at = '' AND expires_at > $2
		ORDER BY id DESC
		LIMIT 1`, familyID, nowStr).Scan(
		&st.FamilyID, &st.UserID, &st.SessionKind, &st.ClientName, &st.RoleCap, &scopesRaw, &allowedReposRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return &domain.AuthSessionFamilyStatus{FamilyID: familyID, Active: false}, nil
	}
	if err != nil {
		return nil, err
	}
	st.Active = true
	st.SessionKind = normalizeSessionKind(st.SessionKind)
	st.Scopes = unmarshalStringSlice(scopesRaw)
	st.AllowedRepos = unmarshalStringSlice(allowedReposRaw)
	return &st, nil
}

// RotateAuthSession atomically rotates a refresh session token with reuse detection.
func (s *Store) RotateAuthSession(ctx context.Context, oldTokenHash, newTokenHash string, newExpiresAt time.Time, userAgent, ip string) (domain.AuthSession, string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.AuthSession{}, "", err
	}
	defer func() { _ = tx.Rollback() }()
	row := tx.QueryRowContext(ctx, `
		SELECT id, family_id, user_id, token_hash, rotated_from_id, consumed_at, revoked_at, expires_at, user_agent, ip, created_at, session_kind, client_name, role_cap, scopes_json, allowed_repos_json
		FROM auth_sessions WHERE token_hash = $1 FOR UPDATE`, oldTokenHash)
	cur, err := scanAuthSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.AuthSession{}, "", domain.ErrUnauthorized
	}
	if err != nil {
		return domain.AuthSession{}, "", err
	}
	now := time.Now().UTC()
	if !cur.ConsumedAt.IsZero() || !cur.RevokedAt.IsZero() {
		_, _ = tx.ExecContext(ctx, `UPDATE auth_sessions SET revoked_at = $1 WHERE family_id = $2 AND revoked_at = ''`, formatTime(now), cur.FamilyID)
		_ = tx.Commit()
		return domain.AuthSession{}, cur.FamilyID, domain.ErrTokenReused
	}
	if !cur.ExpiresAt.After(now) {
		_, _ = tx.ExecContext(ctx, `UPDATE auth_sessions SET revoked_at = $1 WHERE id = $2`, formatTime(now), cur.ID)
		_ = tx.Commit()
		return domain.AuthSession{}, "", domain.ErrUnauthorized
	}
	if _, err := tx.ExecContext(ctx, `UPDATE auth_sessions SET consumed_at = $1 WHERE id = $2`, formatTime(now), cur.ID); err != nil {
		return domain.AuthSession{}, "", err
	}
	if userAgent == "" {
		userAgent = cur.UserAgent
	}
	if ip == "" {
		ip = cur.IP
	}
	newID, err := businessid.New()
	if err != nil {
		return domain.AuthSession{}, "", err
	}
	next := domain.AuthSession{
		ID:            newID,
		FamilyID:      cur.FamilyID,
		UserID:        cur.UserID,
		TokenHash:     newTokenHash,
		RotatedFromID: cur.ID,
		ExpiresAt:     newExpiresAt,
		UserAgent:     userAgent,
		IP:            ip,
		CreatedAt:     now,
		SessionKind:   cur.SessionKind,
		ClientName:    cur.ClientName,
		RoleCap:       cur.RoleCap,
		Scopes:        cur.Scopes,
		AllowedRepos:  cur.AllowedRepos,
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO auth_sessions (id, family_id, user_id, token_hash, rotated_from_id, consumed_at, revoked_at, expires_at, user_agent, ip, created_at, session_kind, client_name, role_cap, scopes_json, allowed_repos_json)
		VALUES ($1,$2,$3,$4,$5,'','',$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		next.ID, next.FamilyID, next.UserID, next.TokenHash, next.RotatedFromID,
		formatTime(next.ExpiresAt), next.UserAgent, next.IP, formatTime(next.CreatedAt),
		next.SessionKind, next.ClientName, next.RoleCap, marshalJSONString(next.Scopes, "[]"), marshalJSONString(next.AllowedRepos, "[]")); err != nil {
		return domain.AuthSession{}, "", err
	}
	if err := tx.Commit(); err != nil {
		return domain.AuthSession{}, "", err
	}
	return next, "", nil
}

// RevokeAuthSessionFamily revokes all sessions belonging to familyID.
func (s *Store) RevokeAuthSessionFamily(ctx context.Context, familyID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE auth_sessions SET revoked_at = $1 WHERE family_id = $2 AND revoked_at = ''`, formatTime(time.Now().UTC()), familyID)
	return err
}

// ListActiveAuthSessions lists non-consumed, non-revoked, unexpired sessions joined with usernames.
func (s *Store) ListActiveAuthSessions(ctx context.Context, userID string) ([]domain.AuthSession, error) {
	nowStr := formatTime(time.Now().UTC())
	uid := strings.TrimSpace(userID)
	rows, err := s.db.QueryContext(ctx, `
		SELECT s.id, s.family_id, s.user_id, u.username, s.rotated_from_id, s.expires_at, s.user_agent, s.ip, s.created_at,
		       s.session_kind, s.client_name, s.role_cap, s.scopes_json, s.allowed_repos_json
		FROM auth_sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.consumed_at = '' AND s.revoked_at = '' AND s.expires_at > $1
		  AND ($2 = '' OR s.user_id = $2)
		ORDER BY s.created_at DESC`, nowStr, uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.AuthSession, 0)
	for rows.Next() {
		var sess domain.AuthSession
		var expStr, crtStr, scopesRaw, reposRaw string
		if err := rows.Scan(
			&sess.ID, &sess.FamilyID, &sess.UserID, &sess.Username, &sess.RotatedFromID,
			&expStr, &sess.UserAgent, &sess.IP, &crtStr,
			&sess.SessionKind, &sess.ClientName, &sess.RoleCap, &scopesRaw, &reposRaw,
		); err != nil {
			return nil, err
		}
		sess.ExpiresAt = parseTime(expStr)
		sess.CreatedAt = parseTime(crtStr)
		sess.SessionKind = normalizeSessionKind(sess.SessionKind)
		sess.Scopes = unmarshalStringSlice(scopesRaw)
		sess.AllowedRepos = unmarshalStringSlice(reposRaw)
		out = append(out, sess)
	}
	return out, rows.Err()
}

// DeleteExpiredAuthSessions prunes sessions expired, revoked, or consumed before the cutoff time.
func (s *Store) DeleteExpiredAuthSessions(ctx context.Context, before time.Time) error {
	cutoff := formatTime(before.UTC())
	_, err := s.db.ExecContext(ctx, `
		DELETE FROM auth_sessions
		WHERE expires_at < $1
		   OR (revoked_at != '' AND revoked_at < $1)
		   OR (consumed_at != '' AND consumed_at < $1)`, cutoff)
	return err
}
