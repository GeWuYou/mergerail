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

// GetOrCreateSystemSecret atomically reads or inserts a named internal server secret.
func (s *Store) GetOrCreateSystemSecret(ctx context.Context, key string, generator func() (string, error)) (string, error) {
	var existing string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM system_secrets WHERE key = $1`, key).Scan(&existing)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	val, err := generator()
	if err != nil {
		return "", err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO system_secrets (key, value, created_at) VALUES ($1, $2, $3)
		ON CONFLICT (key) DO NOTHING`, key, val, formatTime(time.Now().UTC()))
	if err != nil {
		return "", err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM system_secrets WHERE key = $1`, key).Scan(&existing); err != nil {
		return "", err
	}
	return existing, nil
}

func scanUser(scanner interface{ Scan(...any) error }) (domain.User, error) {
	var u domain.User
	var createdStr, updatedStr, lastLoginStr string
	err := scanner.Scan(&u.ID, &u.Username, &u.DisplayName, &u.AvatarURL, &u.Email, &u.Source, &u.ExternalID, &u.Role, &u.RoleID, &u.Disabled, &createdStr, &updatedStr, &lastLoginStr)
	if err != nil {
		return domain.User{}, err
	}
	u.CreatedAt = parseTime(createdStr)
	u.UpdatedAt = parseTime(updatedStr)
	u.LastLoginAt = parseOptionalTime(lastLoginStr)
	return u, nil
}

// UpsertUserByExternal upserts an OAuth user by (source, external_id) or username.
func (s *Store) UpsertUserByExternal(ctx context.Context, u domain.User, defaultRole string) (domain.User, error) {
	now := time.Now().UTC()
	var existingID string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE source = $1 AND external_id = $2 LIMIT 1`, u.Source, u.ExternalID).Scan(&existingID)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE lower(username) = lower($1) LIMIT 1`, u.Username).Scan(&existingID)
	}
	if err == nil && existingID != "" {
		_, updErr := s.db.ExecContext(ctx, `
			UPDATE users SET display_name=$1, avatar_url=$2, email=$3, source=$4, external_id=$5, updated_at=$6, last_login_at=$7
			WHERE id=$8`,
			u.DisplayName, u.AvatarURL, u.Email, u.Source, u.ExternalID, formatTime(now), formatTime(now), existingID)
		if updErr != nil {
			return domain.User{}, updErr
		}
		found, fErr := s.GetUserByID(ctx, existingID)
		if fErr != nil || found == nil {
			return domain.User{}, fErr
		}
		return *found, nil
	}
	if strings.TrimSpace(u.ID) == "" {
		id, idErr := businessid.New()
		if idErr != nil {
			return domain.User{}, idErr
		}
		u.ID = id
	}
	if strings.TrimSpace(u.Role) == "" {
		u.Role = defaultRole
		if u.Role == "" {
			u.Role = string(domain.UserRoleViewer)
		}
	}
	u.CreatedAt = now
	u.UpdatedAt = now
	u.LastLoginAt = now
	return s.CreateUser(ctx, u)
}

// EnsureBreakGlassUser returns or creates the built-in break-glass admin user.
func (s *Store) EnsureBreakGlassUser(ctx context.Context) (domain.User, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE source = 'break_glass' LIMIT 1`).Scan(&id)
	if err == nil && id != "" {
		u, uErr := s.GetUserByID(ctx, id)
		if uErr != nil || u == nil {
			return domain.User{}, uErr
		}
		return *u, nil
	}
	return s.CreateUser(ctx, domain.User{
		Username:    "admin",
		DisplayName: "Break-Glass Admin",
		Source:      "break_glass",
		Role:        string(domain.UserRoleAdmin),
	})
}

// GetUserByID fetches a user by UUIDv7 ID.
func (s *Store) GetUserByID(ctx context.Context, id string) (*domain.User, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, username, display_name, avatar_url, email, source, external_id, role, role_id, disabled, created_at, updated_at, last_login_at FROM users WHERE id = $1`, id)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// ListUsers returns all users ordered by username.
func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, username, display_name, avatar_url, email, source, external_id, role, role_id, disabled, created_at, updated_at, last_login_at FROM users ORDER BY username ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.User, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CreateUser inserts a new user row.
func (s *Store) CreateUser(ctx context.Context, u domain.User) (domain.User, error) {
	now := time.Now().UTC()
	if strings.TrimSpace(u.ID) == "" {
		id, err := businessid.New()
		if err != nil {
			return domain.User{}, err
		}
		u.ID = id
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = now
	}
	if u.UpdatedAt.IsZero() {
		u.UpdatedAt = now
	}
	if u.RoleID == "" && u.Role != "" {
		_ = s.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE lower(slug) = lower($1)`, u.Role).Scan(&u.RoleID)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users (id, username, display_name, avatar_url, email, source, external_id, role, role_id, disabled, created_at, updated_at, last_login_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		u.ID, u.Username, u.DisplayName, u.AvatarURL, u.Email, u.Source, u.ExternalID, u.Role, u.RoleID, u.Disabled,
		formatTime(u.CreatedAt), formatTime(u.UpdatedAt), formatOptionalTime(u.LastLoginAt))
	return u, err
}

// UpdateUserRoleAndStatus updates a user's role slug, role_id, and disabled flag.
func (s *Store) UpdateUserRoleAndStatus(ctx context.Context, id, role string, disabled bool) (domain.User, error) {
	var roleID string
	_ = s.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE lower(slug) = lower($1)`, role).Scan(&roleID)
	res, err := s.db.ExecContext(ctx, `UPDATE users SET role=$1, role_id=$2, disabled=$3, updated_at=$4 WHERE id=$5`,
		role, roleID, disabled, formatTime(time.Now().UTC()), id)
	if err != nil {
		return domain.User{}, err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return domain.User{}, domain.ErrUserNotFound
	}
	u, err := s.GetUserByID(ctx, id)
	if err != nil || u == nil {
		return domain.User{}, domain.ErrUserNotFound
	}
	return *u, nil
}

// DeleteUser removes a user by ID.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}

// SaveUserGiteaOAuthToken persists encrypted upstream OAuth tokens for userID.
func (s *Store) SaveUserGiteaOAuthToken(ctx context.Context, userID, accessEnc, refreshEnc string, expiresAt *time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE users SET oauth_access_token_enc=$1, oauth_refresh_token_enc=$2, oauth_token_expires_at=$3, updated_at=$4
		WHERE id=$5`, accessEnc, refreshEnc, formatOptionalTimePtr(expiresAt), formatTime(time.Now().UTC()), userID)
	return err
}

// GetUserGiteaOAuthToken loads encrypted upstream OAuth tokens for userID.
func (s *Store) GetUserGiteaOAuthToken(ctx context.Context, userID string) (string, string, *time.Time, error) {
	var acc, ref, exp string
	err := s.db.QueryRowContext(ctx, `SELECT oauth_access_token_enc, oauth_refresh_token_enc, oauth_token_expires_at FROM users WHERE id = $1`, userID).Scan(&acc, &ref, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil, nil
	}
	return acc, ref, parseOptionalTimePtr(exp), err
}

// TouchUserLastLogin updates a user's last_login_at timestamp.
func (s *Store) TouchUserLastLogin(ctx context.Context, userID string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET last_login_at=$1 WHERE id=$2`, formatTime(at), userID)
	return err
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
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO auth_sessions (id, family_id, user_id, token_hash, rotated_from_id, consumed_at, revoked_at, expires_at, user_agent, ip, created_at, session_kind, client_name, role_cap, scopes_json, allowed_repos_json)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		sess.ID, sess.FamilyID, sess.UserID, sess.TokenHash, sess.RotatedFromID,
		formatOptionalTime(sess.ConsumedAt), formatOptionalTime(sess.RevokedAt), formatTime(sess.ExpiresAt),
		sess.UserAgent, sess.IP, formatTime(sess.CreatedAt), sess.SessionKind, sess.ClientName, sess.RoleCap,
		marshalJSONString(sess.Scopes, "[]"), marshalJSONString(sess.AllowedRepos, "[]"))
	return sess, err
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

// GetAuthSessionFamilyStatus inspects whether familyID has an active non-revoked session.
func (s *Store) GetAuthSessionFamilyStatus(ctx context.Context, familyID string) (*domain.AuthSessionFamilyStatus, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, family_id, user_id, token_hash, rotated_from_id, consumed_at, revoked_at, expires_at, user_agent, ip, created_at, session_kind, client_name, role_cap, scopes_json, allowed_repos_json
		FROM auth_sessions WHERE family_id = $1 ORDER BY created_at DESC LIMIT 1`, familyID)
	sess, err := scanAuthSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	return &domain.AuthSessionFamilyStatus{
		FamilyID:     sess.FamilyID,
		UserID:       sess.UserID,
		Active:       sess.RevokedAt.IsZero() && sess.ExpiresAt.After(now),
		SessionKind:  sess.SessionKind,
		ClientName:   sess.ClientName,
		RoleCap:      sess.RoleCap,
		Scopes:       sess.Scopes,
		AllowedRepos: sess.AllowedRepos,
	}, nil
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
		return domain.AuthSession{}, "", domain.ErrUnauthorized
	}
	if _, err := tx.ExecContext(ctx, `UPDATE auth_sessions SET consumed_at = $1 WHERE id = $2`, formatTime(now), cur.ID); err != nil {
		return domain.AuthSession{}, "", err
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

// ListActiveAuthSessions lists non-consumed, non-revoked, unexpired sessions.
func (s *Store) ListActiveAuthSessions(ctx context.Context, userID string) ([]domain.AuthSession, error) {
	nowStr := formatTime(time.Now().UTC())
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, family_id, user_id, token_hash, rotated_from_id, consumed_at, revoked_at, expires_at, user_agent, ip, created_at, session_kind, client_name, role_cap, scopes_json, allowed_repos_json
		FROM auth_sessions
		WHERE consumed_at = '' AND revoked_at = '' AND expires_at > $1
		  AND ($2 = '' OR user_id = $3)
		ORDER BY created_at DESC`, nowStr, userID, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.AuthSession, 0)
	for rows.Next() {
		sess, err := scanAuthSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

// DeleteExpiredAuthSessions prunes expired auth sessions.
func (s *Store) DeleteExpiredAuthSessions(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE expires_at < $1`, formatTime(before))
	return err
}

// CreateAPIToken persists a revocable service API token.
func (s *Store) CreateAPIToken(ctx context.Context, tok domain.APIToken) (domain.APIToken, error) {
	if strings.TrimSpace(tok.ID) == "" {
		id, err := businessid.New()
		if err != nil {
			return domain.APIToken{}, err
		}
		tok.ID = id
	}
	if tok.CreatedAt.IsZero() {
		tok.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO api_tokens (id, name, user_id, role, scopes_json, allowed_repos_json, token_prefix, token_hash, last_used_at, expires_at, revoked_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		tok.ID, tok.Name, tok.UserID, tok.Role, marshalJSONString(tok.Scopes, "[]"), marshalJSONString(tok.AllowedRepos, "[]"),
		tok.TokenPrefix, tok.TokenHash, formatOptionalTimePtr(tok.LastUsedAt), formatOptionalTimePtr(tok.ExpiresAt), formatOptionalTimePtr(tok.RevokedAt), formatTime(tok.CreatedAt))
	return tok, err
}

func scanAPIToken(scanner interface{ Scan(...any) error }) (domain.APIToken, error) {
	var t domain.APIToken
	var scopesRaw, reposRaw, lastUsed, expires, revoked, created string
	err := scanner.Scan(&t.ID, &t.Name, &t.UserID, &t.Role, &scopesRaw, &reposRaw, &t.TokenPrefix, &t.TokenHash, &lastUsed, &expires, &revoked, &created)
	if err != nil {
		return domain.APIToken{}, err
	}
	t.Scopes = unmarshalStringSlice(scopesRaw)
	t.AllowedRepos = unmarshalStringSlice(reposRaw)
	t.LastUsedAt = parseOptionalTimePtr(lastUsed)
	t.ExpiresAt = parseOptionalTimePtr(expires)
	t.RevokedAt = parseOptionalTimePtr(revoked)
	t.CreatedAt = parseTime(created)
	return t, nil
}

// FindAPITokenByHash locates an API token by its SHA-256 hash.
func (s *Store) FindAPITokenByHash(ctx context.Context, tokenHash string) (*domain.APIToken, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, name, user_id, role, scopes_json, allowed_repos_json, token_prefix, token_hash, last_used_at, expires_at, revoked_at, created_at FROM api_tokens WHERE token_hash = $1`, tokenHash)
	t, err := scanAPIToken(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// TouchAPIToken records last_used_at on an API token.
func (s *Store) TouchAPIToken(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET last_used_at=$1 WHERE id=$2`, formatTime(at), id)
	return err
}

// ListAPITokens returns API tokens optionally filtered by userID.
func (s *Store) ListAPITokens(ctx context.Context, userID string) ([]domain.APIToken, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, user_id, role, scopes_json, allowed_repos_json, token_prefix, token_hash, last_used_at, expires_at, revoked_at, created_at
		FROM api_tokens WHERE ($1 = '' OR user_id = $2) ORDER BY created_at DESC`, userID, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.APIToken, 0)
	for rows.Next() {
		t, err := scanAPIToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeAPIToken marks an API token revoked.
func (s *Store) RevokeAPIToken(ctx context.Context, id, ownerUserID string, allowAny bool) error {
	nowStr := formatTime(time.Now().UTC())
	var res sql.Result
	var err error
	if allowAny {
		res, err = s.db.ExecContext(ctx, `UPDATE api_tokens SET revoked_at=$1 WHERE id=$2 AND revoked_at=''`, nowStr, id)
	} else {
		res, err = s.db.ExecContext(ctx, `UPDATE api_tokens SET revoked_at=$1 WHERE id=$2 AND user_id=$3 AND revoked_at=''`, nowStr, id, ownerUserID)
	}
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return domain.ErrNotFound
	}
	return nil
}
