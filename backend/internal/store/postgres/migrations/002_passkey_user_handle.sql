ALTER TABLE user_passkeys ADD COLUMN IF NOT EXISTS user_handle TEXT NOT NULL DEFAULT '';

UPDATE user_passkeys
SET user_handle = 'mr:uid:' || user_id
WHERE user_handle = '';
