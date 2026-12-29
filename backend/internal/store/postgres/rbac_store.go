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
		       (SELECT COUNT(1) FROM users u WHERE lower(u.role) = lower(r.slug))
		FROM roles r ORDER BY r.rank ASC, r.slug ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.RoleRecord, 0)
	for rows.Next() {
		var r domain.RoleRecord
		var createdStr, updatedStr string
		if err := rows.Scan(&r.ID, &r.Slug, &r.Name, &r.Description, &r.IsSystem, &r.Rank, &createdStr, &updatedStr, &r.UserCount); err != nil {
			return nil, err
		}
		r.CreatedAt = parseTime(createdStr)
		r.UpdatedAt = parseTime(updatedStr)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		perms, err := s.loadRolePermissions(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Permissions = perms
	}
	return out, nil
}

// GetRoleByID fetches one RBAC role by UUIDv7 ID.
func (s *Store) GetRoleByID(ctx context.Context, id string) (*domain.RoleRecord, error) {
	var r domain.RoleRecord
	var createdStr, updatedStr string
	err := s.db.QueryRowContext(ctx, `
		SELECT r.id, r.slug, r.name, r.description, r.is_system, r.rank, r.created_at, r.updated_at,
		       (SELECT COUNT(1) FROM users u WHERE lower(u.role) = lower(r.slug))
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
	err := s.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE lower(slug) = lower($1)`, strings.TrimSpace(slug)).Scan(&id)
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
	now := time.Now().UTC()
	if strings.TrimSpace(role.ID) == "" {
		id, err := businessid.New()
		if err != nil {
			return domain.RoleRecord{}, err
		}
		role.ID = id
	}
	role.CreatedAt = now
	role.UpdatedAt = now
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.RoleRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO roles (id, slug, name, description, is_system, rank, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		role.ID, role.Slug, role.Name, role.Description, role.IsSystem, role.Rank, formatTime(role.CreatedAt), formatTime(role.UpdatedAt)); err != nil {
		return domain.RoleRecord{}, err
	}
	for _, capName := range permissions {
		if _, err := tx.ExecContext(ctx, `INSERT INTO role_permissions (role_id, capability, created_at) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, role.ID, capName, formatTime(now)); err != nil {
			return domain.RoleRecord{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.RoleRecord{}, err
	}
	created, err := s.GetRoleByID(ctx, role.ID)
	if err != nil || created == nil {
		return domain.RoleRecord{}, err
	}
	return *created, nil
}

// UpdateRole updates metadata on an existing RBAC role.
func (s *Store) UpdateRole(ctx context.Context, role domain.RoleRecord) (domain.RoleRecord, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE roles SET slug=$1, name=$2, description=$3, rank=$4, updated_at=$5 WHERE id=$6`,
		role.Slug, role.Name, role.Description, role.Rank, formatTime(time.Now().UTC()), role.ID)
	if err != nil {
		return domain.RoleRecord{}, err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return domain.RoleRecord{}, domain.ErrRoleNotFound
	}
	updated, err := s.GetRoleByID(ctx, role.ID)
	if err != nil || updated == nil {
		return domain.RoleRecord{}, domain.ErrRoleNotFound
	}
	return *updated, nil
}

// DeleteRole deletes a non-system RBAC role if unused.
func (s *Store) DeleteRole(ctx context.Context, id string) error {
	existing, err := s.GetRoleByID(ctx, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return domain.ErrRoleNotFound
	}
	if existing.IsSystem {
		return domain.ErrSystemRoleProtected
	}
	if existing.UserCount > 0 {
		return domain.ErrRoleInUse
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM roles WHERE id = $1`, id)
	return err
}

// SetRolePermissions atomically replaces all capabilities for roleID.
func (s *Store) SetRolePermissions(ctx context.Context, roleID string, permissions []string) (domain.RoleRecord, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.RoleRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_id = $1`, roleID); err != nil {
		return domain.RoleRecord{}, err
	}
	nowStr := formatTime(time.Now().UTC())
	for _, capName := range permissions {
		if _, err := tx.ExecContext(ctx, `INSERT INTO role_permissions (role_id, capability, created_at) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, roleID, capName, nowStr); err != nil {
			return domain.RoleRecord{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.RoleRecord{}, err
	}
	updated, err := s.GetRoleByID(ctx, roleID)
	if err != nil || updated == nil {
		return domain.RoleRecord{}, domain.ErrRoleNotFound
	}
	return *updated, nil
}

// GetRolePermissionsBySlug returns sorted capabilities for a role slug.
func (s *Store) GetRolePermissionsBySlug(ctx context.Context, slug string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT rp.capability FROM role_permissions rp
		JOIN roles r ON r.id = rp.role_id
		WHERE lower(r.slug) = lower($1)
		ORDER BY rp.capability ASC`, strings.TrimSpace(slug))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]string, 0)
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
