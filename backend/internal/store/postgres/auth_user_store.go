package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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

// UpsertUserByExternal atomically upserts an OAuth user by (source, external_id),
// falling back to username matching ONLY for unlinked rows in the same source or pre-provisioned
// manual accounts (never matching break_glass or other external providers).
func (s *Store) UpsertUserByExternal(ctx context.Context, u domain.User, defaultRole string) (domain.User, error) {
	u.Source = strings.TrimSpace(u.Source)
	u.ExternalID = strings.TrimSpace(u.ExternalID)
	u.Username = strings.TrimSpace(u.Username)
	if u.Source == "" || u.ExternalID == "" {
		return domain.User{}, fmt.Errorf("%w: source and non-empty external_id are required", domain.ErrInvalidPolicy)
	}
	if u.Username == "" {
		return domain.User{}, fmt.Errorf("%w: username is required", domain.ErrInvalidPolicy)
	}

	now := time.Now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	existingID, err := findExistingExternalUserTx(ctx, tx, u.Source, u.ExternalID, u.Username)
	if err != nil {
		return domain.User{}, err
	}
	var out domain.User
	if existingID != "" {
		out, err = updateExternalUserTx(ctx, tx, existingID, u, now)
	} else {
		out, err = insertExternalUserTx(ctx, tx, u, defaultRole, now)
	}
	if err != nil {
		return domain.User{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.User{}, err
	}
	return out, nil
}

func findExistingExternalUserTx(ctx context.Context, tx *sql.Tx, source, extID, username string) (string, error) {
	var existingID string
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM users WHERE source = $1 AND external_id != '' AND external_id = $2 LIMIT 1`,
		source, extID).Scan(&existingID)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx,
			`SELECT id FROM users WHERE source IN ($1, 'manual') AND external_id = '' AND lower(username) = lower($2) LIMIT 1`,
			source, username).Scan(&existingID)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	return existingID, nil
}

func updateExternalUserTx(ctx context.Context, tx *sql.Tx, existingID string, u domain.User, now time.Time) (domain.User, error) {
	_, err := tx.ExecContext(ctx, `
		UPDATE users SET
			username = $1,
			display_name = $2,
			avatar_url = $3,
			email = $4,
			source = CASE WHEN source = 'manual' AND $5 != '' THEN $6 ELSE source END,
			external_id = CASE WHEN $7 != '' THEN $8 ELSE external_id END,
			updated_at = $9,
			last_login_at = $10
		WHERE id = $11`,
		u.Username, u.DisplayName, u.AvatarURL, u.Email,
		u.Source, u.Source, u.ExternalID, u.ExternalID,
		formatTime(now), formatTime(now), existingID)
	if err != nil {
		return domain.User{}, err
	}
	return scanUser(tx.QueryRowContext(ctx,
		`SELECT id, username, display_name, avatar_url, email, source, external_id, role, role_id, disabled, created_at, updated_at, last_login_at FROM users WHERE id = $1`,
		existingID))
}

func insertExternalUserTx(ctx context.Context, tx *sql.Tx, u domain.User, defaultRole string, now time.Time) (domain.User, error) {
	if strings.TrimSpace(u.ID) == "" {
		id, err := businessid.New()
		if err != nil {
			return domain.User{}, err
		}
		u.ID = id
	}
	if strings.TrimSpace(u.Role) == "" {
		u.Role = defaultRole
		if u.Role == "" {
			u.Role = string(domain.UserRoleViewer)
		}
	}
	if u.RoleID == "" && u.Role != "" {
		_ = tx.QueryRowContext(ctx, `SELECT id FROM roles WHERE lower(slug) = lower($1)`, u.Role).Scan(&u.RoleID)
	}
	u.CreatedAt = now
	u.UpdatedAt = now
	u.LastLoginAt = now
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, username, display_name, avatar_url, email, source, external_id, role, role_id, disabled, created_at, updated_at, last_login_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		u.ID, u.Username, u.DisplayName, u.AvatarURL, u.Email, u.Source, u.ExternalID, u.Role, u.RoleID, u.Disabled,
		formatTime(u.CreatedAt), formatTime(u.UpdatedAt), formatOptionalTime(u.LastLoginAt)); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

// EnsureBreakGlassUser returns or creates the built-in break-glass admin user ("admin-token").
func (s *Store) EnsureBreakGlassUser(ctx context.Context) (domain.User, error) {
	now := time.Now().UTC()
	var roleID string
	_ = s.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE lower(slug) = 'admin'`).Scan(&roleID)
	if roleID == "" {
		roleID = domain.SystemRoleAdminID
	}
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE source = 'break_glass' AND lower(username) = 'admin-token' LIMIT 1`).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, err
	}
	if id != "" {
		_, _ = s.db.ExecContext(ctx, `UPDATE users SET role = 'admin', role_id = $1, disabled = FALSE, last_login_at = $2, updated_at = $3 WHERE id = $4`,
			roleID, formatTime(now), formatTime(now), id)
		u, uErr := s.GetUserByID(ctx, id)
		if uErr != nil || u == nil {
			return domain.User{}, uErr
		}
		return *u, nil
	}
	newID, idErr := businessid.New()
	if idErr != nil {
		return domain.User{}, idErr
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO users (id, username, display_name, avatar_url, email, source, external_id, role, role_id, disabled, created_at, updated_at, last_login_at)
		VALUES ($1,'admin-token','Admin Token','','','break_glass','break-glass-admin','admin',$2,FALSE,$3,$4,$5)`,
		newID, roleID, formatTime(now), formatTime(now), formatTime(now)); err != nil {
		return domain.User{}, err
	}
	u, uErr := s.GetUserByID(ctx, newID)
	if uErr != nil || u == nil {
		if uErr != nil {
			return domain.User{}, uErr
		}
		return domain.User{
			ID:          newID,
			Username:    "admin-token",
			DisplayName: "Admin Token",
			Source:      "break_glass",
			ExternalID:  "break-glass-admin",
			Role:        string(domain.UserRoleAdmin),
			RoleID:      roleID,
			CreatedAt:   now,
			UpdatedAt:   now,
			LastLoginAt: now,
		}, nil
	}
	return *u, nil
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

// ListUsers returns all users ordered by username and ID.
func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, username, display_name, avatar_url, email, source, external_id, role, role_id, disabled, created_at, updated_at, last_login_at FROM users ORDER BY username ASC, id ASC`)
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

// CreateUser inserts a pre-provisioned user account bound to an existing role, enforcing case-insensitive unique usernames.
func (s *Store) CreateUser(ctx context.Context, u domain.User) (domain.User, error) {
	username := strings.TrimSpace(u.Username)
	if username == "" {
		return domain.User{}, domain.ErrInvalidPolicy
	}
	displayName := strings.TrimSpace(u.DisplayName)
	if displayName == "" {
		displayName = username
	}
	source := strings.TrimSpace(u.Source)
	if source == "" {
		source = "manual"
	}
	roleSlug := domain.NormalizeRoleSlug(u.Role)
	if roleSlug == "" {
		roleSlug = "viewer"
	}
	now := time.Now().UTC()
	newID := strings.TrimSpace(u.ID)
	if newID == "" {
		id, err := businessid.New()
		if err != nil {
			return domain.User{}, err
		}
		newID = id
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	roleID, canonicalSlug, err := resolveRoleBySlug(ctx, tx, roleSlug)
	if err != nil {
		return domain.User{}, err
	}
	var dup int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM users WHERE lower(username) = lower($1)`, username).Scan(&dup); err != nil {
		return domain.User{}, err
	}
	if dup > 0 {
		return domain.User{}, domain.ErrUserAlreadyExists
	}

	nowStr := formatTime(now)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, username, display_name, avatar_url, email, source, external_id, role, role_id, disabled, created_at, updated_at, last_login_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		newID, username, displayName, strings.TrimSpace(u.AvatarURL), strings.TrimSpace(u.Email),
		source, strings.TrimSpace(u.ExternalID), canonicalSlug, roleID, u.Disabled,
		nowStr, nowStr, formatOptionalTime(u.LastLoginAt)); err != nil {
		return domain.User{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.User{}, err
	}
	got, err := s.GetUserByID(ctx, newID)
	if err != nil {
		return domain.User{}, err
	}
	if got == nil {
		return domain.User{}, domain.ErrNotFound
	}
	return *got, nil
}

func ensureOtherActiveAdminTx(ctx context.Context, tx *sql.Tx, excludeUserID string) error {
	otherAdmins, err := countOtherActiveAdminsTx(ctx, tx, excludeUserID)
	if err != nil {
		return err
	}
	if otherAdmins == 0 {
		return domain.ErrLastAdmin
	}
	return nil
}

// UpdateUserRoleAndStatus updates a user's role slug, role_id, and disabled flag while preventing
// demotion/disabling of the last active admin and revoking active sessions when disabled.
func (s *Store) UpdateUserRoleAndStatus(ctx context.Context, id, role string, disabled bool) (domain.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var curRole, curRoleID string
	var curDisabled bool
	if err := tx.QueryRowContext(ctx, `SELECT role, role_id, disabled FROM users WHERE id = $1`, id).Scan(&curRole, &curRoleID, &curDisabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.User{}, domain.ErrUserNotFound
		}
		return domain.User{}, err
	}
	targetRoleID, canonicalRole, err := resolveRoleBySlug(ctx, tx, role)
	if err != nil {
		return domain.User{}, err
	}
	curIsAdmin, err := roleHasUsersManageTx(ctx, tx, curRoleID, curRole)
	if err != nil {
		return domain.User{}, err
	}
	nextIsAdmin, err := roleHasUsersManageTx(ctx, tx, targetRoleID, canonicalRole)
	if err != nil {
		return domain.User{}, err
	}
	if curIsAdmin && !curDisabled && (!nextIsAdmin || disabled) {
		if err := ensureOtherActiveAdminTx(ctx, tx, id); err != nil {
			return domain.User{}, err
		}
	}
	nowStr := formatTime(time.Now().UTC())
	if _, err := tx.ExecContext(ctx, `UPDATE users SET role=$1, role_id=$2, disabled=$3, updated_at=$4 WHERE id=$5`,
		canonicalRole, targetRoleID, disabled, nowStr, id); err != nil {
		return domain.User{}, err
	}
	if disabled {
		if _, err := tx.ExecContext(ctx, `UPDATE auth_sessions SET revoked_at = $1 WHERE user_id = $2 AND revoked_at = ''`, nowStr, id); err != nil {
			return domain.User{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.User{}, err
	}
	u, err := s.GetUserByID(ctx, id)
	if err != nil || u == nil {
		return domain.User{}, domain.ErrUserNotFound
	}
	return *u, nil
}

// DeleteUser removes a user by ID while preventing deletion of the last active administrator.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var curRole, curRoleID string
	var curDisabled bool
	err = tx.QueryRowContext(ctx, `SELECT role, role_id, disabled FROM users WHERE id = $1`, id).Scan(&curRole, &curRoleID, &curDisabled)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrUserNotFound
	}
	if err != nil {
		return err
	}
	curIsAdmin, err := roleHasUsersManageTx(ctx, tx, curRoleID, curRole)
	if err != nil {
		return err
	}
	if curIsAdmin && !curDisabled {
		if err := ensureOtherActiveAdminTx(ctx, tx, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE cli_auth_requests SET approved_user_id = '' WHERE approved_user_id = $1`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, id); err != nil {
		return err
	}
	return tx.Commit()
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
