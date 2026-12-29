-- 022: Persist Forge App installation metadata (e.g. GitHub App installations & token refresh audit).

CREATE TABLE IF NOT EXISTS forge_installations (
  provider TEXT NOT NULL,
  installation_id INTEGER NOT NULL,
  app_id TEXT NOT NULL DEFAULT '',
  account_login TEXT NOT NULL DEFAULT '',
  token_expires_at TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL,
  PRIMARY KEY (provider, installation_id)
);
