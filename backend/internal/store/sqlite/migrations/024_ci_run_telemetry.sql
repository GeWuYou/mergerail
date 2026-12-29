-- 024: CI job and test-level execution telemetry for denominator-accurate flake rates.

CREATE TABLE IF NOT EXISTS ci_run_telemetry (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  repo_full_name TEXT NOT NULL,
  job_name TEXT NOT NULL,
  test_name TEXT NOT NULL DEFAULT '',
  head_sha TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  outcome TEXT NOT NULL,
  observed_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_ci_run_telemetry_repo_time
  ON ci_run_telemetry(repo_full_name, observed_at DESC);

CREATE INDEX IF NOT EXISTS idx_ci_run_telemetry_job_time
  ON ci_run_telemetry(job_name, observed_at DESC);
