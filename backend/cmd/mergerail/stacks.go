package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/GeWuYou/mergerail/internal/railclient"
)

func runStacks(ctx context.Context, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		args = []string{"list"}
	}
	cli, err := makeClient(opts)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		return runStacksList(ctx, cli, opts, args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown stacks subcommand %q (expected: list)", args[0])
	}
}

func runStacksList(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("stacks list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: mergerail stacks list <owner/repo> [--json]")
	}
	owner, repo, err := parseRepoArg(fs.Arg(0))
	if err != nil {
		return err
	}
	res, err := cli.ListRepoStacks(ctx, owner, repo)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, res)
	}
	if len(res.Stacks) == 0 {
		outf(stdout, "No active PR stacks discovered for %s.\n", res.RepoFullName)
		return nil
	}
	outf(stdout, "Active PR stacks for %s (%d):\n", res.RepoFullName, len(res.Stacks))
	for _, st := range res.Stacks {
		outf(stdout, "  tip=#%-4d base=%-12s state=%-8s members=%v\n",
			st.TipPrNumber, st.RootBaseBranch, st.State, st.MemberPrs)
	}
	return nil
}
