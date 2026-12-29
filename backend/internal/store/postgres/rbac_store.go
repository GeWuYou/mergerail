package postgres

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/businessid"
	"github.com/GeWuYou/mergerail/internal/domain"
)

type pgRowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func resolveRoleBySlug(ctx context.Context, q pgRowQuerier, slug string) (string, string, error) {
	norm := domain.NormalizeRoleSlug(slug)
	if norm == "" {
		return "", "", domain.ErrRoleNotFound
	}
	var id, canonicalSlug string
	err := q.QueryRowContext(ctx, `SELECT id, slug FROM roles WHERE lower(slug) = lower($1) LIMIT 1`, norm).Scan(&id, &canonicalSlug)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", domain.ErrRoleNotFound
	}
	if err != nil {
		return "", "", err
	}
	return id, canonicalSlug, nil
}

func roleHasUsersManageTx(ctx context.Context, tx *sql.Tx, roleID, roleSlug string) (bool, error) {
	if strings.EqualFold(strings.TrimSpace(roleSlug), "admin") {
		return true, nil
	}
	if strings.TrimSpace(roleID) == "" {
		return false, nil
	}
	var count int
	err := tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM role_permissions WHERE role_id = $1 AND capability = 'users.manage'`,
		roleID).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func countOtherActiveAdminsTx(ctx context.Context, tx *sql.Tx, excludeUserID string) (int, error) {
	var count int
	err := tx.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT u.id)
		FROM users u
		LEFT JOIN role_permissions rp ON rp.role_id = u.role_id AND rp.capability = 'users.manage'
		WHERE u.disabled = FALSE AND u.id != $1 AND (lower(u.role) = 'admin' OR rp.capability = 'users.manage')`,
		excludeUserID).Scan(&count)
	return count, err
}

func normalizeUniqueCapabilities(perms []string) []string {
	seen := make(map[string]struct{}, len(perms))
	out := make([]string, 0, len(perms))
	for _, raw := range perms {
		c := strings.TrimSpace(raw)
		if c == "" {
			continue
		}
		if _, dup := seen[c]; dup {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func (s *Store) loadRolePermissions(ctx context.Context, roleID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT capability FROM role_permissions WHERE role_id = $1 ORDER BY capability ASC`, roleID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]string, 0)
	for rows.Next() {
		var capName string
		if err := rows.Scan(&capName); err != nil {
			return nil, err
		}
		out = append(out, capName)
	}
	return out, rows.Err()
}

// ListRoles returns all RBAC roles with permissions and user counts.
func (s *Store) ListRoles(ctx context.Context) ([]domain.RoleRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, r.slug, r.name, r.description, r.is_system, r.rank, r.created_at, r.updated_at,
		       (SELECT COUNT(1) FROM users u WHERE u.role_id = r.id OR (u.role_id = '' AND lower(u.role) = lower(r.slug)))
		FROM roles r ORDER BY r.rank ASC, r.slug ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.RoleRecord, 0)
	indexByID := make(map[string]int)
	for rows.Next() {
		var r domain.RoleRecord
		var createdStr, updatedStr string
		if err := rows.Scan(&r.ID, &r.Slug, &r.Name, &r.Description, &r.IsSystem, &r.Rank, &createdStr, &updatedStr, &r.UserCount); err != nil {
			return nil, err
		}
		r.Permissions = make([]string, 0)
		r.CreatedAt = parseTime(createdStr)
		r.UpdatedAt = parseTime(updatedStr)
		indexByID[r.ID] = len(out)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	permRows, err := s.db.QueryContext(ctx, `SELECT role_id, capability FROM role_permissions ORDER BY role_id ASC, capability ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = permRows.Close() }()
	for permRows.Next() {
		var roleID, capName string
		if err := permRows.Scan(&roleID, &capName); err != nil {
			return nil, err
		}
		if idx, ok := indexByID[roleID]; ok {
			out[idx].Permissions = append(out[idx].Permissions, capName)
		}
	}
	return out, permRows.Err()
}

// GetRoleByID fetches one RBAC role by UUIDv7 ID.
func (s *Store) GetRoleByID(ctx context.Context, id string) (*domain.RoleRecord, error) {
	var r domain.RoleRecord
	var createdStr, updatedStr string
	err := s.db.QueryRowContext(ctx, `
		SELECT r.id, r.slug, r.name, r.description, r.is_system, r.rank, r.created_at, r.updated_at,
		       (SELECT COUNT(1) FROM users u WHERE u.role_id = r.id OR (u.role_id = '' AND lower(u.role) = lower(r.slug)))
		FROM roles r WHERE r.id = $1`, id).Scan(&r.ID, &r.Slug, &r.Name, &r.Description, &r.IsSystem, &r.Rank, &createdStr, &updatedStr, &r.UserCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.CreatedAt = parseTime(createdStr)
	r.UpdatedAt = parseTime(updatedStr)
	r.Permissions, err = s.loadRolePermissions(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// GetRoleBySlug fetches one RBAC role by slug (case-insensitive).
func (s *Store) GetRoleBySlug(ctx context.Context, slug string) (*domain.RoleRecord, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE lower(slug) = lower($1) LIMIT 1`, domain.NormalizeRoleSlug(slug)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.GetRoleByID(ctx, id)
}

// CreateRole inserts a custom RBAC role and its capabilities atomically.
func (s *Store) CreateRole(ctx context.Context, role domain.RoleRecord, permissions []string) (domain.RoleRecord, error) {
	slug := domain.NormalizeRoleSlug(role.Slug)
	name := strings.TrimSpace(role.Name)
	desc := strings.TrimSpace(role.Description)
	if !domain.IsValidRoleSlug(slug) || name == "" {
		return domain.RoleRecord{}, domain.ErrInvalidPolicy
	}
	cleanPerms := normalizeUniqueCapabilities(permissions)
	newID := strings.TrimSpace(role.ID)
	if newID == "" {
		id, err := businessid.New()
		if err != nil {
			return domain.RoleRecord{}, err
		}
		newID = id
	}
	nowStr := formatTime(time.Now().UTC())

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.RoleRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM roles WHERE lower(slug) = lower($1)`, slug).Scan(&exists); err != nil {
		return domain.RoleRecord{}, err
	}
	if exists > 0 {
		return domain.RoleRecord{}, domain.ErrRoleAlreadyExists
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO roles (id, slug, name, description, is_system, rank, created_at, updated_at)
		VALUES ($1,$2,$3,$4,FALSE,$5,$6,$7)`,
		newID, slug, name, desc, role.Rank, nowStr, nowStr); err != nil {
		return domain.RoleRecord{}, err
	}
	for _, capName := range cleanPerms {
		if _, err := tx.ExecContext(ctx, `INSERT INTO role_permissions (role_id, capability, created_at) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, newID, capName, nowStr); err != nil {
			return domain.RoleRecord{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.RoleRecord{}, err
	}
	created, err := s.GetRoleByID(ctx, newID)
	if err != nil {
		return domain.RoleRecord{}, err
	}
	if created == nil {
		return domain.RoleRecord{}, domain.ErrNotFound
	}
	return *created, nil
}

func resolveUpdatedRoleSlugTx(ctx context.Context, tx *sql.Tx, roleID, curSlug, desiredSlug string, isSystem bool) (string, error) {
	candidate := domain.NormalizeRoleSlug(desiredSlug)
	if candidate == "" || candidate == strings.ToLower(curSlug) {
		return curSlug, nil
	}
	if isSystem {
		return "", domain.ErrSystemRoleProtected
	}
	if !domain.IsValidRoleSlug(candidate) {
		return "", domain.ErrInvalidPolicy
	}
	var dup int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM roles WHERE lower(slug) = lower($1) AND id != $2`, candidate, roleID).Scan(&dup); err != nil {
		return "", err
	}
	if dup > 0 {
		return "", domain.ErrRoleAlreadyExists
	}
	return candidate, nil
}

// UpdateRole updates metadata (and cascades slug renames for non-system roles) on an existing RBAC role.
func (s *Store) UpdateRole(ctx context.Context, role domain.RoleRecord) (domain.RoleRecord, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.RoleRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var curSlug, curName string
	var isSys bool
	err = tx.QueryRowContext(ctx, `SELECT slug, name, is_system FROM roles WHERE id = $1`, role.ID).Scan(&curSlug, &curName, &isSys)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RoleRecord{}, domain.ErrRoleNotFound
	}
	if err != nil {
		return domain.RoleRecord{}, err
	}

	nextSlug, err := resolveUpdatedRoleSlugTx(ctx, tx, role.ID, curSlug, role.Slug, isSys)
	if err != nil {
		return domain.RoleRecord{}, err
	}
	nextName := strings.TrimSpace(role.Name)
	if nextName == "" {
		nextName = curName
	}
	nextDesc := strings.TrimSpace(role.Description)
	nowStr := formatTime(time.Now().UTC())
	if _, err := tx.ExecContext(ctx, `
		UPDATE roles SET slug=$1, name=$2, description=$3, rank=$4, updated_at=$5 WHERE id=$6`,
		nextSlug, nextName, nextDesc, role.Rank, nowStr, role.ID); err != nil {
		return domain.RoleRecord{}, err
	}
	if nextSlug != curSlug {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET role = $1, updated_at = $2 WHERE role_id = $3 OR (role_id = '' AND lower(role) = lower($4))`, nextSlug, nowStr, role.ID, curSlug); err != nil {
			return domain.RoleRecord{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE api_tokens SET role = $1 WHERE lower(role) = lower($2)`, nextSlug, curSlug); err != nil {
			return domain.RoleRecord{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE auth_sessions SET role_cap = $1 WHERE lower(role_cap) = lower($2)`, nextSlug, curSlug); err != nil {
			return domain.RoleRecord{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE cli_auth_requests SET approved_role = $1 WHERE lower(approved_role) = lower($2)`, nextSlug, curSlug); err != nil {
			return domain.RoleRecord{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.RoleRecord{}, err
	}
	updated, err := s.GetRoleByID(ctx, role.ID)
	if err != nil {
		return domain.RoleRecord{}, err
	}
	if updated == nil {
		return domain.RoleRecord{}, domain.ErrRoleNotFound
	}
	return *updated, nil
}

// DeleteRole deletes a non-system RBAC role when no users, active tokens, active sessions, or pending CLI auth requests reference it.
func (s *Store) DeleteRole(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var slug string
	var isSys bool
	err = tx.QueryRowContext(ctx, `SELECT slug, is_system FROM roles WHERE id = $1`, id).Scan(&slug, &isSys)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrRoleNotFound
	}
	if err != nil {
		return err
	}
	if isSys {
		return domain.ErrSystemRoleProtected
	}

	var assigned int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM users WHERE role_id = $1 OR lower(role) = lower($2)`, id, slug).Scan(&assigned); err != nil {
		return err
	}
	if assigned > 0 {
		return domain.ErrRoleInUse
	}
	nowStr := formatTime(time.Now().UTC())
	var activeTokens int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM api_tokens WHERE lower(role) = lower($1) AND revoked_at = '' AND (expires_at = '' OR expires_at > $2)`,
		slug, nowStr).Scan(&activeTokens); err != nil {
		return err
	}
	if activeTokens > 0 {
		return domain.ErrRoleInUse
	}
	var activeSessions int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM auth_sessions WHERE lower(role_cap) = lower($1) AND consumed_at = '' AND revoked_at = '' AND expires_at > $2`,
		slug, nowStr).Scan(&activeSessions); err != nil {
		return err
	}
	if activeSessions > 0 {
		return domain.ErrRoleInUse
	}
	var pendingCLI int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM cli_auth_requests WHERE lower(approved_role) = lower($1) AND status IN ('pending', 'approved') AND expires_at > $2`,
		slug, nowStr).Scan(&pendingCLI); err != nil {
		return err
	}
	if pendingCLI > 0 {
		return domain.ErrRoleInUse
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM roles WHERE id = $1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// SetRolePermissions atomically replaces all capabilities for roleID while preventing admin lockout.
func (s *Store) SetRolePermissions(ctx context.Context, roleID string, permissions []string) (domain.RoleRecord, error) {
	cleanPerms := normalizeUniqueCapabilities(permissions)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.RoleRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var slug string
	var isSys bool
	err = tx.QueryRowContext(ctx, `SELECT slug, is_system FROM roles WHERE id = $1`, roleID).Scan(&slug, &isSys)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RoleRecord{}, domain.ErrRoleNotFound
	}
	if err != nil {
		return domain.RoleRecord{}, err
	}
	if isSys && strings.EqualFold(slug, "admin") {
		hasUsersManage := false
		for _, p := range cleanPerms {
			if p == "users.manage" {
				hasUsersManage = true
				break
			}
		}
		if !hasUsersManage {
			return domain.RoleRecord{}, domain.ErrAdminLockout
		}
	}

	nowStr := formatTime(time.Now().UTC())
	if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_id = $1`, roleID); err != nil {
		return domain.RoleRecord{}, err
	}
	for _, capName := range cleanPerms {
		if _, err := tx.ExecContext(ctx, `INSERT INTO role_permissions (role_id, capability, created_at) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, roleID, capName, nowStr); err != nil {
			return domain.RoleRecord{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE roles SET updated_at = $1 WHERE id = $2`, nowStr, roleID); err != nil {
		return domain.RoleRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.RoleRecord{}, err
	}
	updated, err := s.GetRoleByID(ctx, roleID)
	if err != nil {
		return domain.RoleRecord{}, err
	}
	if updated == nil {
		return domain.RoleRecord{}, domain.ErrRoleNotFound
	}
	return *updated, nil
}

// GetRolePermissionsBySlug returns sorted capabilities for a role slug.
func (s *Store) GetRolePermissionsBySlug(ctx context.Context, slug string) ([]string, error) {
	roleID, _, err := resolveRoleBySlug(ctx, s.db, slug)
	if err != nil {
		return nil, err
	}
	return s.loadRolePermissions(ctx, roleID)
}
