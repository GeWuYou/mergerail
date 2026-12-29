-- 021: Index credential role references for fail-closed RBAC delete guards and rename cascades.

CREATE INDEX IF NOT EXISTS idx_api_tokens_role_lower
  ON api_tokens(lower(role));

CREATE INDEX IF NOT EXISTS idx_auth_sessions_role_cap_lower
  ON auth_sessions(lower(role_cap));
