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

const cliAuthCols = `
	id, user_code, device_code_hash, code_challenge, loopback_uri, flow_kind, oauth_client_id,
	oauth_state, oauth_resource, client_name, requested_ip, requested_preset, status,
	approved_user_id, approved_role, approved_scopes_json, allowed_repos_json,
	approved_expires_in_days, auth_code_hash, auth_code_expires_at, expires_at, created_at`

func scanCLIAuthRequest(scanner interface{ Scan(...any) error }) (domain.CLIAuthRequest, error) {
	var r domain.CLIAuthRequest
	var statusStr, scopesRaw, reposRaw, authExp, exp, created string
	err := scanner.Scan(
		&r.ID, &r.UserCode, &r.DeviceCodeHash, &r.CodeChallenge, &r.LoopbackURI, &r.FlowKind, &r.OAuthClientID,
		&r.OAuthState, &r.OAuthResource, &r.ClientName, &r.RequestedIP, &r.RequestedPreset, &statusStr,
		&r.ApprovedUserID, &r.ApprovedRole, &scopesRaw, &reposRaw,
		&r.ApprovedExpiresDays, &r.AuthCodeHash, &authExp, &exp, &created,
	)
	if err != nil {
		return domain.CLIAuthRequest{}, err
	}
	r.Status = domain.CLIAuthRequestStatus(statusStr)
	r.ApprovedScopes = unmarshalStringSlice(scopesRaw)
	r.AllowedRepos = unmarshalStringSlice(reposRaw)
	r.AuthCodeExpiresAt = parseOptionalTime(authExp)
	r.ExpiresAt = parseTime(exp)
	r.CreatedAt = parseTime(created)
	return r, nil
}

// CreateCLIAuthRequest persists a pending CLI/MCP browser OAuth2 authorization request.
func (s *Store) CreateCLIAuthRequest(ctx context.Context, req domain.CLIAuthRequest) (domain.CLIAuthRequest, error) {
	if strings.TrimSpace(req.ID) == "" {
		id, err := businessid.New()
		if err != nil {
			return domain.CLIAuthRequest{}, err
		}
		req.ID = id
	}
	if req.CreatedAt.IsZero() {
		req.CreatedAt = time.Now().UTC()
	}
	if req.Status == "" {
		req.Status = domain.CLIAuthStatusPending
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO cli_auth_requests (`+cliAuthCols+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)`,
		req.ID, req.UserCode, req.DeviceCodeHash, req.CodeChallenge, req.LoopbackURI, req.FlowKind, req.OAuthClientID,
		req.OAuthState, req.OAuthResource, req.ClientName, req.RequestedIP, req.RequestedPreset, string(req.Status),
		req.ApprovedUserID, req.ApprovedRole, marshalJSONString(req.ApprovedScopes, "[]"), marshalJSONString(req.AllowedRepos, "[]"),
		req.ApprovedExpiresDays, req.AuthCodeHash, formatOptionalTime(req.AuthCodeExpiresAt), formatTime(req.ExpiresAt), formatTime(req.CreatedAt))
	return req, err
}

// GetCLIAuthRequestByID fetches a CLI auth request by ID.
func (s *Store) GetCLIAuthRequestByID(ctx context.Context, id string) (*domain.CLIAuthRequest, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+cliAuthCols+` FROM cli_auth_requests WHERE id = $1`, id)
	r, err := scanCLIAuthRequest(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// GetCLIAuthRequestByDeviceHash fetches a CLI auth request by device code hash.
func (s *Store) GetCLIAuthRequestByDeviceHash(ctx context.Context, deviceCodeHash string) (*domain.CLIAuthRequest, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+cliAuthCols+` FROM cli_auth_requests WHERE device_code_hash = $1`, deviceCodeHash)
	r, err := scanCLIAuthRequest(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// GetCLIAuthRequestByAuthCodeHash fetches a CLI auth request by authorization code hash.
func (s *Store) GetCLIAuthRequestByAuthCodeHash(ctx context.Context, authCodeHash string) (*domain.CLIAuthRequest, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+cliAuthCols+` FROM cli_auth_requests WHERE auth_code_hash = $1`, authCodeHash)
	r, err := scanCLIAuthRequest(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ApproveCLIAuthRequest approves a pending CLI/MCP authorization request.
func (s *Store) ApproveCLIAuthRequest(ctx context.Context, id, userID, role string, scopes []string, expiresInDays int, authCodeHash string, authCodeExpiresAt time.Time) (domain.CLIAuthRequest, error) {
	return s.ApproveCLIAuthRequestWithRepos(ctx, id, userID, role, scopes, nil, expiresInDays, authCodeHash, authCodeExpiresAt)
}

// ApproveCLIAuthRequestWithRepos approves a pending CLI/MCP authorization request and persists optional allowed_repos.
func (s *Store) ApproveCLIAuthRequestWithRepos(
	ctx context.Context,
	id, userID, role string,
	scopes, allowedRepos []string,
	expiresInDays int,
	authCodeHash string,
	authCodeExpiresAt time.Time,
) (domain.CLIAuthRequest, error) {
	now := time.Now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.CLIAuthRequest{}, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE cli_auth_requests
		SET status='approved',
		    approved_user_id=$1,
		    approved_role=$2,
		    approved_scopes_json=$3,
		    allowed_repos_json=$4,
		    approved_expires_in_days=$5,
		    auth_code_hash=$6,
		    auth_code_expires_at=$7
		WHERE id=$8 AND status='pending' AND expires_at > $9`,
		userID, role, marshalJSONString(scopes, "[]"), marshalJSONString(allowedRepos, "[]"),
		expiresInDays, authCodeHash, formatOptionalTime(authCodeExpiresAt), id, formatTime(now))
	if err != nil {
		return domain.CLIAuthRequest{}, err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		existing, qErr := scanCLIAuthRequest(tx.QueryRowContext(ctx, `SELECT `+cliAuthCols+` FROM cli_auth_requests WHERE id = $1`, id))
		if errors.Is(qErr, sql.ErrNoRows) {
			return domain.CLIAuthRequest{}, domain.ErrNotFound
		}
		if qErr != nil {
			return domain.CLIAuthRequest{}, qErr
		}
		if existing.Status == domain.CLIAuthStatusPending && now.After(existing.ExpiresAt) {
			_, _ = tx.ExecContext(ctx, `UPDATE cli_auth_requests SET status='expired' WHERE id=$1 AND status='pending'`, id)
			_ = tx.Commit()
			return domain.CLIAuthRequest{}, domain.ErrVersionConflict
		}
		return domain.CLIAuthRequest{}, domain.ErrVersionConflict
	}
	updated, err := scanCLIAuthRequest(tx.QueryRowContext(ctx, `SELECT `+cliAuthCols+` FROM cli_auth_requests WHERE id = $1`, id))
	if err != nil {
		return domain.CLIAuthRequest{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.CLIAuthRequest{}, err
	}
	return updated, nil
}

// DenyCLIAuthRequest denies a pending CLI/MCP authorization request.
func (s *Store) DenyCLIAuthRequest(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE cli_auth_requests SET status='denied' WHERE id=$1 AND status='pending'`, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ConsumeCLIAuthRequest atomically transitions an approved CLI auth request to consumed.
func (s *Store) ConsumeCLIAuthRequest(ctx context.Context, id string) (domain.CLIAuthRequest, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE cli_auth_requests SET status='consumed' WHERE id=$1 AND status='approved'`, id)
	if err != nil {
		return domain.CLIAuthRequest{}, err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return domain.CLIAuthRequest{}, domain.ErrNotFound
	}
	req, err := s.GetCLIAuthRequestByID(ctx, id)
	if err != nil || req == nil {
		return domain.CLIAuthRequest{}, domain.ErrNotFound
	}
	return *req, nil
}

// PruneExpiredCLIAuthRequests removes expired CLI auth requests.
func (s *Store) PruneExpiredCLIAuthRequests(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM cli_auth_requests WHERE expires_at < $1`, formatTime(before))
	return err
}

// CreateOAuthClient inserts a dynamically registered RFC 7591 OAuth 2.1 client.
func (s *Store) CreateOAuthClient(ctx context.Context, client domain.OAuthClient) (domain.OAuthClient, error) {
	now := time.Now().UTC()
	if client.CreatedAt.IsZero() {
		client.CreatedAt = now
	}
	if client.LastUsedAt.IsZero() {
		client.LastUsedAt = now
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO oauth_clients (client_id, client_name, redirect_uris_json, token_endpoint_auth_method, created_at, last_used_at)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		client.ClientID, client.ClientName, marshalJSONString(client.RedirectURIs, "[]"),
		client.TokenEndpointAuthMethod, formatTime(client.CreatedAt), formatTime(client.LastUsedAt))
	return client, err
}

// GetOAuthClientByID fetches an OAuth client by client_id.
func (s *Store) GetOAuthClientByID(ctx context.Context, clientID string) (*domain.OAuthClient, error) {
	var c domain.OAuthClient
	var urisRaw, created, lastUsed string
	err := s.db.QueryRowContext(ctx, `SELECT client_id, client_name, redirect_uris_json, token_endpoint_auth_method, created_at, last_used_at FROM oauth_clients WHERE client_id = $1`, clientID).
		Scan(&c.ClientID, &c.ClientName, &urisRaw, &c.TokenEndpointAuthMethod, &created, &lastUsed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.RedirectURIs = unmarshalStringSlice(urisRaw)
	c.CreatedAt = parseTime(created)
	c.LastUsedAt = parseTime(lastUsed)
	return &c, nil
}

// TouchOAuthClient updates last_used_at for an OAuth client.
func (s *Store) TouchOAuthClient(ctx context.Context, clientID string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE oauth_clients SET last_used_at=$1 WHERE client_id=$2`, formatTime(at), clientID)
	return err
}

// PruneOAuthClients deletes stale OAuth clients older than before and enforces the maxKeep cap,
// preferring to evict clients without active or recent authorization requests first.
func (s *Store) PruneOAuthClients(ctx context.Context, before time.Time, maxKeep int) error {
	now := time.Now().UTC()
	if !before.IsZero() {
		if _, err := s.db.ExecContext(ctx, `
			DELETE FROM oauth_clients
			WHERE last_used_at < $1
			  AND NOT EXISTS (
				SELECT 1 FROM cli_auth_requests r
				WHERE r.oauth_client_id = oauth_clients.client_id
				  AND r.status IN ('pending', 'approved')
				  AND r.expires_at > $2
			  )`, formatTime(before.UTC()), formatTime(now)); err != nil {
			return err
		}
	}
	if maxKeep > 0 {
		recentCutoff := before.UTC()
		if recentCutoff.IsZero() {
			recentCutoff = now.Add(-24 * time.Hour)
		}
		if _, err := s.db.ExecContext(ctx, `
			DELETE FROM oauth_clients
			WHERE client_id NOT IN (
				SELECT c.client_id
				FROM oauth_clients c
				ORDER BY
					CASE WHEN EXISTS (
						SELECT 1 FROM cli_auth_requests r
						WHERE r.oauth_client_id = c.client_id
						  AND (
							(r.status IN ('pending', 'approved') AND r.expires_at > $1)
							OR r.created_at >= $2
						  )
					) THEN 1 ELSE 0 END DESC,
					c.last_used_at DESC
				LIMIT $3
			)`, formatTime(now), formatTime(recentCutoff), maxKeep); err != nil {
			return err
		}
	}
	return nil
}

// CreatePasskey inserts a WebAuthn passkey credential.
func (s *Store) CreatePasskey(ctx context.Context, pk domain.PasskeyCredential) (domain.PasskeyCredential, error) {
	if strings.TrimSpace(pk.ID) == "" {
		id, err := businessid.New()
		if err != nil {
			return domain.PasskeyCredential{}, err
		}
		pk.ID = id
	}
	if pk.CreatedAt.IsZero() {
		pk.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO user_passkeys (id, user_id, user_handle, name, credential_id, public_key, attestation_type, aaguid, sign_count, transports_json, backup_eligible, backup_state, clone_warning, credential_json, last_used_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		pk.ID, pk.UserID, pk.UserHandle, pk.Name, pk.CredentialID, pk.PublicKey, pk.AttestationType, pk.AAGUID,
		int64(pk.SignCount), marshalJSONString(pk.Transports, "[]"), pk.BackupEligible, pk.BackupState, pk.CloneWarning,
		pk.CredentialJSON, formatOptionalTimePtr(pk.LastUsedAt), formatTime(pk.CreatedAt))
	return pk, err
}

func scanPasskey(scanner interface{ Scan(...any) error }) (domain.PasskeyCredential, error) {
	var pk domain.PasskeyCredential
	var signCount int64
	var transportsRaw, lastUsed, created string
	err := scanner.Scan(
		&pk.ID, &pk.UserID, &pk.UserHandle, &pk.Username, &pk.Name, &pk.CredentialID, &pk.PublicKey, &pk.AttestationType, &pk.AAGUID,
		&signCount, &transportsRaw, &pk.BackupEligible, &pk.BackupState, &pk.CloneWarning, &pk.CredentialJSON, &lastUsed, &created,
	)
	if err != nil {
		return domain.PasskeyCredential{}, err
	}
	if signCount > 0 {
		pk.SignCount = uint32(signCount) //nolint:gosec // G115: WebAuthn sign counter is unsigned 32-bit integer
	}
	pk.Transports = unmarshalStringSlice(transportsRaw)
	pk.LastUsedAt = parseOptionalTimePtr(lastUsed)
	pk.CreatedAt = parseTime(created)
	return pk, nil
}

// GetPasskeyByCredentialID loads a passkey by credential_id.
func (s *Store) GetPasskeyByCredentialID(ctx context.Context, credentialID string) (*domain.PasskeyCredential, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT p.id, p.user_id, p.user_handle, u.username, p.name, p.credential_id, p.public_key, p.attestation_type, p.aaguid,
		       p.sign_count, p.transports_json, p.backup_eligible, p.backup_state, p.clone_warning, p.credential_json, p.last_used_at, p.created_at
		FROM user_passkeys p
		JOIN users u ON u.id = p.user_id
		WHERE p.credential_id = $1`, credentialID)
	pk, err := scanPasskey(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &pk, nil
}

// ListPasskeys lists registered passkeys optionally filtered by userID.
func (s *Store) ListPasskeys(ctx context.Context, userID string) ([]domain.PasskeyCredential, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.user_id, p.user_handle, u.username, p.name, p.credential_id, p.public_key, p.attestation_type, p.aaguid,
		       p.sign_count, p.transports_json, p.backup_eligible, p.backup_state, p.clone_warning, p.credential_json, p.last_used_at, p.created_at
		FROM user_passkeys p
		JOIN users u ON u.id = p.user_id
		WHERE ($1 = '' OR p.user_id = $2)
		ORDER BY p.created_at DESC`, userID, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.PasskeyCredential, 0)
	for rows.Next() {
		pk, err := scanPasskey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, pk)
	}
	return out, rows.Err()
}

// CountPasskeys returns total registered passkeys belonging to active users.
func (s *Store) CountPasskeys(ctx context.Context) (int, error) {
	var cnt int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(1)
		FROM user_passkeys p
		JOIN users u ON u.id = p.user_id
		WHERE u.disabled = FALSE`).Scan(&cnt)
	return cnt, err
}

// UpdatePasskeyUsage updates WebAuthn sign_count, backup flags, and last_used_at.
func (s *Store) UpdatePasskeyUsage(ctx context.Context, id string, signCount uint32, backupEligible, backupState, cloneWarning bool, credentialJSON, userHandle string, usedAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE user_passkeys
		SET sign_count=$1, backup_eligible=$2, backup_state=$3, clone_warning=$4,
		    credential_json=$5, user_handle = CASE WHEN user_handle = '' THEN $6 ELSE user_handle END,
		    last_used_at=$7
		WHERE id=$8`, int64(signCount), backupEligible, backupState, cloneWarning, credentialJSON, userHandle, formatTime(usedAt), id)
	return err
}

// RenamePasskey renames a passkey owned by ownerUserID (or any if allowAny).
func (s *Store) RenamePasskey(ctx context.Context, id, ownerUserID string, allowAny bool, name string) (domain.PasskeyCredential, error) {
	var res sql.Result
	var err error
	if allowAny {
		res, err = s.db.ExecContext(ctx, `UPDATE user_passkeys SET name=$1 WHERE id=$2`, name, id)
	} else {
		res, err = s.db.ExecContext(ctx, `UPDATE user_passkeys SET name=$1 WHERE id=$2 AND user_id=$3`, name, id, ownerUserID)
	}
	if err != nil {
		return domain.PasskeyCredential{}, err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return domain.PasskeyCredential{}, domain.ErrNotFound
	}
	row := s.db.QueryRowContext(ctx, `
		SELECT p.id, p.user_id, p.user_handle, u.username, p.name, p.credential_id, p.public_key, p.attestation_type, p.aaguid,
		       p.sign_count, p.transports_json, p.backup_eligible, p.backup_state, p.clone_warning, p.credential_json, p.last_used_at, p.created_at
		FROM user_passkeys p
		JOIN users u ON u.id = p.user_id
		WHERE p.id = $1`, id)
	return scanPasskey(row)
}

// DeletePasskey deletes a passkey owned by ownerUserID (or any if allowAny).
func (s *Store) DeletePasskey(ctx context.Context, id, ownerUserID string, allowAny bool) error {
	var res sql.Result
	var err error
	if allowAny {
		res, err = s.db.ExecContext(ctx, `DELETE FROM user_passkeys WHERE id=$1`, id)
	} else {
		res, err = s.db.ExecContext(ctx, `DELETE FROM user_passkeys WHERE id=$1 AND user_id=$2`, id, ownerUserID)
	}
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return domain.ErrNotFound
	}
	return nil
}
