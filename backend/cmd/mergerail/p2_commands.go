package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

func runPolicyRulesEval(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("policy rules-eval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", "", "Optional repository full name (owner/repo)")
	baseBranch := fs.String("base-branch", "main", "Target base branch")
	changedFiles := fs.String("changed-files", "", "Comma-separated changed file paths")
	labels := fs.String("labels", "", "Comma-separated PR labels")
	codeowners := fs.String("codeowners", "", "Comma-separated CODEOWNERS owners")
	codeownersContent := fs.String("codeowners-content", "", "Optional inline CODEOWNERS text")
	rulesJSON := fs.String("rules", "", "Optional JSON array of PolicyRule objects")
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	req := generated.PolicyRulesEvalRequest{
		BaseBranch: strings.TrimSpace(*baseBranch),
	}
	if r := strings.TrimSpace(*repo); r != "" {
		req.Repo = &r
	}
	if files := splitCSVFlag(*changedFiles); len(files) > 0 {
		req.ChangedFiles = &files
	}
	if lbls := splitCSVFlag(*labels); len(lbls) > 0 {
		req.Labels = &lbls
	}
	if owners := splitCSVFlag(*codeowners); len(owners) > 0 {
		req.Codeowners = &owners
	}
	if cc := *codeownersContent; strings.TrimSpace(cc) != "" {
		req.CodeownersContent = &cc
	}
	if strings.TrimSpace(*rulesJSON) != "" {
		var parsed []generated.PolicyRule
		if err := json.Unmarshal([]byte(*rulesJSON), &parsed); err != nil {
			return fmt.Errorf("parse --rules JSON: %w", err)
		}
		req.Rules = &parsed
	}
	res, err := cli.EvaluatePolicyRules(ctx, req)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, res)
	}
	outf(stdout, "Matched rules (%d): %s\n", len(res.MatchedRules), strings.Join(res.MatchedRules, ", "))
	if res.PriorityWeight != nil {
		outf(stdout, "  priority_weight=%d\n", *res.PriorityWeight)
	}
	if res.Lane != nil && *res.Lane != "" {
		outf(stdout, "  lane=%s\n", *res.Lane)
	}
	if res.ExtraApprovals > 0 {
		outf(stdout, "  extra_approvals=+%d\n", res.ExtraApprovals)
	}
	if len(res.RequiredChecks) > 0 {
		outf(stdout, "  required_checks=%s\n", strings.Join(res.RequiredChecks, ", "))
	}
	if res.AutoHold {
		outf(stdout, "  auto_hold=true (%s)\n", strVal(res.AutoHoldReason))
	}
	for _, ex := range res.Explanations {
		outf(stdout, "  [%d] %-24s matched=%v reasons=%s\n", ex.Index, ex.RuleName, ex.Matched, strings.Join(ex.Reasons, "; "))
	}
	return nil
}

func runAuditExport(ctx context.Context, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("audit export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "jsonl", "Export format: jsonl|csv")
	category := fs.String("category", "", "Filter category: auth|access|policy|repo|system")
	action := fs.String("action", "", "Filter action name")
	result := fs.String("result", "", "Filter result: success|denied|failed")
	actor := fs.String("actor", "", "Filter actor name")
	q := fs.String("q", "", "Substring search")
	since := fs.String("since", "", "Filter entries since RFC3339 timestamp")
	until := fs.String("until", "", "Filter entries until RFC3339 timestamp")
	outPath := fs.String("out", "", "Optional output file path (defaults to stdout)")
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON envelope")
	if err := fs.Parse(args); err != nil {
		return err
	}
	query := railclient.AuditExportQuery{
		Format:   strings.TrimSpace(*format),
		Category: strings.TrimSpace(*category),
		Action:   strings.TrimSpace(*action),
		Result:   strings.TrimSpace(*result),
		Actor:    strings.TrimSpace(*actor),
		Query:    strings.TrimSpace(*q),
	}
	if strings.TrimSpace(*since) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*since))
		if err != nil {
			return fmt.Errorf("invalid --since: %w", err)
		}
		query.Since = &t
	}
	if strings.TrimSpace(*until) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*until))
		if err != nil {
			return fmt.Errorf("invalid --until: %w", err)
		}
		query.Until = &t
	}
	cli, err := makeClient(opts)
	if err != nil {
		return err
	}
	content, err := cli.ExportSecurityAuditLogs(ctx, query)
	if err != nil {
		return err
	}
	if p := strings.TrimSpace(*outPath); p != "" {
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(stdout, map[string]any{"format": query.Format, "path": p, "bytes": len(content)})
		}
		outf(stdout, "Exported %d bytes (%s) to %s\n", len(content), query.Format, p)
		return nil
	}
	if *asJSON {
		return writeJSON(stdout, map[string]any{"format": query.Format, "content": content})
	}
	_, err = io.WriteString(stdout, content)
	return err
}

func runBackup(ctx context.Context, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "offsite" {
		return fmt.Errorf("usage: mergerail backup offsite <list|push|restore> [flags]")
	}
	sub := args[1:]
	if len(sub) == 0 {
		sub = []string{"list"}
	}
	cli, err := makeClient(opts)
	if err != nil {
		return err
	}
	switch sub[0] {
	case "list":
		return runBackupOffsiteList(ctx, cli, opts, sub[1:], stdout, stderr)
	case "push":
		return runBackupOffsitePush(ctx, cli, opts, sub[1:], stdout, stderr)
	case "restore":
		return runBackupOffsiteRestore(ctx, cli, opts, sub[1:], stdout, stderr)
	case "rotate-keys":
		return runOffsiteBackupsRotateKeys(ctx, cli, opts, sub[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown backup offsite subcommand %q (expected: list|push|restore|rotate-keys)", sub[0])
	}
}

func runBackupOffsiteList(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("backup offsite list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	res, err := cli.ListOffsiteBackups(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, res)
	}
	outf(stdout, "Offsite Backups: enabled=%v provider=%s schedule=%s retention=%d encrypted=%v\n",
		res.Status.Enabled, strVal(res.Status.Provider), strVal(res.Status.Schedule), res.Status.RetentionCount, res.Status.Encrypted)
	for _, o := range res.Objects {
		outf(stdout, "  %-48s %10d bytes  %s\n", o.Key, o.SizeBytes, o.LastModified.Format(time.RFC3339))
	}
	return nil
}

func runBackupOffsitePush(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("backup offsite push", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	res, err := cli.PushOffsiteBackup(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, res)
	}
	outf(stdout, "Uploaded encrypted offsite backup %s (%d bytes, pruned=%d, provider=%s)\n",
		res.Key, res.SizeBytes, res.PrunedCount, res.Provider)
	return nil
}

func runBackupOffsiteRestore(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("backup offsite restore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	key := fs.String("key", "", "Offsite backup object key")
	verifyOnly := fs.Bool("verify-only", false, "Decrypt and run PRAGMA quick_check without replacing target DB")
	targetPath := fs.String("target-path", "", "Optional target database file path")
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	k := strings.TrimSpace(*key)
	if k == "" && fs.NArg() > 0 {
		k = strings.TrimSpace(fs.Arg(0))
	}
	if k == "" {
		return fmt.Errorf("--key is required")
	}
	req := generated.OffsiteBackupRestoreRequest{
		Key:        k,
		VerifyOnly: verifyOnly,
	}
	if tp := strings.TrimSpace(*targetPath); tp != "" {
		req.TargetPath = &tp
	}
	res, err := cli.RestoreOffsiteBackup(ctx, req)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, res)
	}
	outf(stdout, "Offsite restore %s: quick_check=%s verify_only=%v plain_bytes=%d restored_to=%s\n",
		res.Key, res.QuickCheck, res.VerifiedOnly, res.PlainBytes, strVal(res.RestoredTo))
	return nil
}

func runNotifyChatOpsStatus(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("notify chatops-status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	res, err := cli.GetChatOpsStatus(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, res)
	}
	outf(stdout, "ChatOps Status:\n  slack_enabled=%v (%s)\n  feishu_enabled=%v (%s)\n  replay_window_sec=%d allowed_users=%d actions=%s\n",
		res.SlackEnabled, res.SlackCallbackURL, res.FeishuEnabled, res.FeishuCallbackURL,
		res.ReplayWindowSec, res.AllowedUsersCount, strings.Join(res.SupportedActions, ","))
	return nil
}

func runPolicyEffective(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("policy effective", flag.ContinueOnError)
	fs.SetOutput(stderr)
	branch := fs.String("branch", "", "Optional base branch ref (defaults to main)")
	includeRepoFile := fs.Bool("include-repo-file", true, "Include in-repo .mergerail.toml policy file")
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: mergerail policy effective <owner/repo> [--branch BRANCH] [--include-repo-file=true|false] [--json]")
	}
	owner, repo, err := parseRepoArg(fs.Arg(0))
	if err != nil {
		return err
	}
	res, err := cli.GetRepoEffectivePolicy(ctx, owner, repo, strings.TrimSpace(*branch), includeRepoFile)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, res)
	}
	outf(stdout, "Effective Policy for %s (branch=%s, pool=%s, repo_file=%v):\n",
		res.RepoFullName, res.BaseBranch, res.PoolName, res.RepoFilePresent)
	for _, p := range res.Provenance {
		outf(stdout, "  %-36s = %-24v [%s]\n", p.Field, p.Value, p.Source)
	}
	return nil
}

func splitCSVFlag(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}
