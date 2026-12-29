-- 023: Stacked PR atomic groups and cross-repository Depends-On tracking.

CREATE TABLE IF NOT EXISTS pr_stacks (
  id TEXT PRIMARY KEY CHECK (length(id) = 36 AND id GLOB '[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f]-7[0-9a-f][0-9a-f][0-9a-f]-[89ab][0-9a-f][0-9a-f][0-9a-f]-[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'),
  repo_full_name TEXT NOT NULL,
  root_base_branch TEXT NOT NULL,
  tip_pr_number INTEGER NOT NULL,
  member_prs_json TEXT NOT NULL DEFAULT '[]',
  state TEXT NOT NULL DEFAULT 'ACTIVE',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_pr_stacks_repo_tip_active
  ON pr_stacks(repo_full_name, tip_pr_number)
  WHERE state = 'ACTIVE';

CREATE INDEX IF NOT EXISTS idx_pr_stacks_repo_updated
  ON pr_stacks(repo_full_name, updated_at DESC);

CREATE TABLE IF NOT EXISTS cross_repo_dependencies (
  repo_full_name TEXT NOT NULL,
  pr_number INTEGER NOT NULL,
  target_repo_full_name TEXT NOT NULL,
  target_pr_number INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (repo_full_name, pr_number, target_repo_full_name, target_pr_number)
);

CREATE INDEX IF NOT EXISTS idx_cross_repo_deps_target
  ON cross_repo_dependencies(target_repo_full_name, target_pr_number);
