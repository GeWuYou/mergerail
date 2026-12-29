ALTER TABLE user_passkeys ADD COLUMN user_handle TEXT NOT NULL DEFAULT '';

-- Backfill deterministic handles for credentials created after migration 013 (UUIDv7 users.id).
-- Pre-013 credentials intentionally keep user_handle = '' so they can self-bind their immutable
-- legacy mr:uid:<int> handle upon their first cryptographically verified WebAuthn assertion.
UPDATE user_passkeys
SET user_handle = 'mr:uid:' || user_id
WHERE user_handle = ''
  AND (
    NOT EXISTS (
      SELECT 1 FROM schema_migrations WHERE version = '013_uuidv7_identifiers.sql'
    )
    OR created_at > (
      SELECT applied_at FROM schema_migrations WHERE version = '013_uuidv7_identifiers.sql'
    )
  );
