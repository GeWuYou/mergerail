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

const apiTokenSelectCols = `t.id, t.name, t.user_id, u.username, t.role, t.scopes_json, t.allowed_repos_json, t.token_prefix, t.token_hash, t.last_used_at, t.expires_at, t.revoked_at, t.created_at` //nolint:gosec // G101: SQL column projection list, not a credential

func scanAPIToken(scanner interface{ Scan(...any) error }) (domain.APIToken, error) {
	var t domain.APIToken
	var scopesRaw, reposRaw, lastUsed, expires, revoked, created string
	err := scanner.Scan(
		&t.ID, &t.Name, &t.UserID, &t.Username, &t.Role,
		&scopesRaw, &reposRaw, &t.TokenPrefix, &t.TokenHash,
		&lastUsed, &expires, &revoked, &created,
	)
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

// FindAPITokenByHash locates an API token by its SHA-256 hash.
func (s *Store) FindAPITokenByHash(ctx context.Context, tokenHash string) (*domain.APIToken, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+apiTokenSelectCols+`
		FROM api_tokens t
		JOIN users u ON u.id = t.user_id
		WHERE t.token_hash = $1 LIMIT 1`, tokenHash)
	t, err := scanAPIToken(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// FindAPITokenByID locates an API token by its UUIDv7 ID, returning nil when not found.
func (s *Store) FindAPITokenByID(ctx context.Context, id string) (*domain.APIToken, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+apiTokenSelectCols+`
		FROM api_tokens t
		JOIN users u ON u.id = t.user_id
		WHERE t.id = $1 LIMIT 1`, strings.TrimSpace(id))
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
		SELECT `+apiTokenSelectCols+`
		FROM api_tokens t
		JOIN users u ON u.id = t.user_id
		WHERE ($1 = '' OR t.user_id = $2)
		ORDER BY t.created_at DESC, t.id DESC`, userID, userID)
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
