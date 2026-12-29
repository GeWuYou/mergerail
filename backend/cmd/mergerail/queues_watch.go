package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/railclient"
)

func runQueuesDequeue(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("queues dequeue", flag.ContinueOnError)
	fs.SetOutput(stderr)
	reason := fs.String("reason", "", "Optional dequeue reason")
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return fmt.Errorf("usage: mergerail queues dequeue <owner/repo> <pr> [--reason ...] [--json]")
	}
	owner, repo, err := parseRepoArg(fs.Arg(0))
	if err != nil {
		return err
	}
	pr, err := strconv.Atoi(fs.Arg(1))
	if err != nil || pr <= 0 {
		return fmt.Errorf("invalid PR number %q", fs.Arg(1))
	}
	res, err := cli.DequeuePR(ctx, owner, repo, pr, *reason)
	if err != nil {
		return err
	}
	return outputAction(stdout, *asJSON, res)
}

func runQueuesWatch(ctx context.Context, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("queues watch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoFilter := fs.String("repo", "", "Optional owner/repo to watch a single repository queue")
	timeout := fs.Duration("timeout", 0, "Optional maximum watch duration (e.g. 5m); 0 watches until interrupted")
	pollFallback := fs.Duration("poll-interval", 15*time.Second, "Fallback refresh interval when no SSE event arrives")
	asJSON := fs.Bool("json", opts.JSONOut, "Emit newline-delimited JSON snapshots")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	owner, repo, err := parseOptionalRepoFilter(*repoFilter)
	if err != nil {
		return err
	}
	cli, err := makeClient(opts)
	if err != nil {
		return err
	}
	watchCtx, cancel := withOptionalTimeout(ctx, *timeout)
	defer cancel()

	emit := func() error {
		return emitQueueWatchSnapshot(watchCtx, cli, owner, repo, *asJSON, stdout)
	}
	if err := emit(); err != nil {
		return err
	}
	return loopQueueWatch(watchCtx, cli, *pollFallback, emit, stderr)
}

func parseOptionalRepoFilter(raw string) (string, string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", "", nil
	}
	return parseRepoArg(raw)
}

func withOptionalTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout > 0 {
		return context.WithTimeout(ctx, timeout)
	}
	return ctx, func() {}
}

func emitQueueWatchSnapshot(ctx context.Context, cli *railclient.Client, owner, repo string, asJSON bool, stdout io.Writer) error {
	if owner != "" {
		q, err := cli.GetRepoQueue(ctx, owner, repo)
		if err != nil {
			return err
		}
		if asJSON {
			raw, _ := json.Marshal(q)
			outln(stdout, string(raw))
			return nil
		}
		outf(stdout, "[%s] ", time.Now().UTC().Format(time.RFC3339))
		printRepoQueue(stdout, q)
		return nil
	}
	res, err := cli.ListQueues(ctx)
	if err != nil {
		return err
	}
	if asJSON {
		raw, _ := json.Marshal(res)
		outln(stdout, string(raw))
		return nil
	}
	outf(stdout, "[%s] Watching %d queue(s)\n", time.Now().UTC().Format(time.RFC3339), len(res.Queues))
	for _, q := range res.Queues {
		printRepoQueue(stdout, q)
	}
	return nil
}

func loopQueueWatch(ctx context.Context, cli *railclient.Client, pollFallback time.Duration, emit func() error, stderr io.Writer) error {
	events := cli.SubscribeStream(ctx, railclient.StreamOptions{
		OnError: func(err error) { outf(stderr, "stream notice: %v\n", err) },
	})
	if pollFallback <= 0 {
		pollFallback = 15 * time.Second
	}
	ticker := time.NewTicker(pollFallback)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, open := <-events:
			if !open {
				return nil
			}
			if strings.EqualFold(ev.Event, "invalidate") && !ev.HasTopic("queues") {
				continue
			}
			reportWatchRefresh(ctx, emit, stderr)
		case <-ticker.C:
			reportWatchRefresh(ctx, emit, stderr)
		}
	}
}

func reportWatchRefresh(ctx context.Context, emit func() error, stderr io.Writer) {
	if err := emit(); err != nil && ctx.Err() == nil {
		outf(stderr, "watch refresh failed: %v\n", err)
	}
}
