package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

func runReposOpenPulls(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("repos open-pulls", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: mergerail repos open-pulls <owner/repo> [--json]")
	}
	owner, repo, err := parseRepoArg(fs.Arg(0))
	if err != nil {
		return err
	}
	res, err := cli.ListRepoOpenPulls(ctx, owner, repo)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, res)
	}
	outf(stdout, "Open PRs for %s (%d):\n", res.RepoFullName, len(res.Pulls))
	for _, pr := range res.Pulls {
		status := "ready"
		if pr.AlreadyQueued {
			status = "queued"
		} else if pr.Draft {
			status = "draft"
		}
		outf(stdout, "  #%-4d [%-6s] %-16s %s -> %s  %s\n",
			pr.PrNumber, status, strVal(pr.Author), pr.HeadBranch, pr.BaseBranch, pr.Title)
	}
	return nil
}

func runQueuesEnqueue(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("queues enqueue", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return fmt.Errorf("usage: mergerail queues enqueue <owner/repo> <pr> [--json]")
	}
	owner, repo, err := parseRepoArg(fs.Arg(0))
	if err != nil {
		return err
	}
	pr, err := strconv.Atoi(fs.Arg(1))
	if err != nil || pr <= 0 {
		return fmt.Errorf("invalid PR number %q", fs.Arg(1))
	}
	res, err := cli.EnqueuePR(ctx, owner, repo, pr)
	if err != nil {
		return err
	}
	return outputAction(stdout, *asJSON, res)
}

func runQueuesSetPriority(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("queues set-priority", flag.ContinueOnError)
	fs.SetOutput(stderr)
	weight := fs.Int("weight", -1, "Explicit scheduling priority weight (0-1000, lower runs sooner)")
	tier := fs.String("tier", "", "Priority tier preset (urgent, high, normal, low)")
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return fmt.Errorf("usage: mergerail queues set-priority <owner/repo> <pr> [--weight N] [--tier urgent|high|normal|low] [--json]")
	}
	owner, repo, err := parseRepoArg(fs.Arg(0))
	if err != nil {
		return err
	}
	pr, err := strconv.Atoi(fs.Arg(1))
	if err != nil || pr <= 0 {
		return fmt.Errorf("invalid PR number %q", fs.Arg(1))
	}
	req := generated.SetPriorityRequest{}
	if *weight >= 0 {
		w := *weight
		req.Weight = &w
	}
	if trimmed := strings.TrimSpace(*tier); trimmed != "" {
		t := generated.SetPriorityRequestTier(trimmed)
		req.Tier = &t
	}
	res, err := cli.SetPRPriority(ctx, owner, repo, pr, req)
	if err != nil {
		return err
	}
	return outputAction(stdout, *asJSON, res)
}
