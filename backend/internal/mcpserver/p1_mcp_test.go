package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

type p1FakeBackend struct {
	Backend
	heldPR     int
	unheldPR   int
	dequeuedPR int
}

func (b *p1FakeBackend) GetRepoQueue(_ context.Context, owner, repo string) (generated.RepoQueueView, error) {
	return generated.RepoQueueView{RepoFullName: owner + "/" + repo}, nil
}

func (b *p1FakeBackend) QueueItemDiagnostics(_ context.Context, owner, repo string, pr int, _ string) (generated.QueueItemDiagnostics, error) {
	return generated.QueueItemDiagnostics{
		RepoFullName: owner + "/" + repo,
		PrNumber:     pr,
		Reason:       "merge_confirmation_pending",
	}, nil
}

func (b *p1FakeBackend) HoldPR(_ context.Context, _, _ string, pr int) (generated.ActionResult, error) {
	b.heldPR = pr
	return generated.ActionResult{Ok: true, Message: "held"}, nil
}

func (b *p1FakeBackend) UnholdPR(_ context.Context, _, _ string, pr int) (generated.ActionResult, error) {
	b.unheldPR = pr
	return generated.ActionResult{Ok: true, Message: "unheld"}, nil
}

func (b *p1FakeBackend) DequeuePR(_ context.Context, _, _ string, pr int, reason string) (generated.ActionResult, error) {
	b.dequeuedPR = pr
	return generated.ActionResult{Ok: true, Message: "dequeued " + reason}, nil
}

func (b *p1FakeBackend) ListRepoStacks(_ context.Context, owner, repo string) (generated.PRStackListResponse, error) {
	return generated.PRStackListResponse{
		RepoFullName: owner + "/" + repo,
		Stacks: []generated.PRStack{
			{ID: "0195f7a1-0000-7000-8000-000000000001", RepoFullName: owner + "/" + repo, RootBaseBranch: "main", TipPrNumber: 12, MemberPrs: []int{10, 11, 12}, State: "ACTIVE"},
		},
	}, nil
}

func (b *p1FakeBackend) WaitBatch(_ context.Context, owner, repo string, opts railclient.WaitBatchOptions) (railclient.WaitBatchResult, error) {
	if opts.OnProgress != nil {
		opts.OnProgress(1, "Batch b-1 state=WAITING_CI")
		opts.OnProgress(2, "Batch b-1 state=MERGED")
	}
	return railclient.WaitBatchResult{
		RepoFullName: owner + "/" + repo,
		BatchID:      "b-1",
		State:        "MERGED",
		Terminal:     true,
	}, nil
}

func TestMCPResourceTemplatesProgressNotificationsAndP1Tools(t *testing.T) {
	fb := &p1FakeBackend{}
	srv := New(fb, "v1.0.0-test")

	// 1. resources/templates/list
	tplRaw, _, _, _, _ := srv.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"resources/templates/list"}`))
	if !strings.Contains(string(tplRaw), "mergerail://repos/{owner}/{repo}/queue") ||
		!strings.Contains(string(tplRaw), "mergerail://repos/{owner}/{repo}/prs/{number}") {
		t.Fatalf("unexpected resource templates response: %s", string(tplRaw))
	}

	// 2. Dynamic resources/read matching URI templates
	qRead, _, _, _, _ := srv.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"mergerail://repos/acme/app/queue"}}`))
	if strings.Contains(string(qRead), `"error"`) || !strings.Contains(string(qRead), "acme/app") {
		t.Fatalf("dynamic queue resource read failed: %s", string(qRead))
	}
	prRead, _, _, _, _ := srv.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"mergerail://repos/acme/app/prs/9"}}`))
	if strings.Contains(string(prRead), `"error"`) || !strings.Contains(string(prRead), "merge_confirmation_pending") {
		t.Fatalf("dynamic PR diagnostics resource read failed: %s", string(prRead))
	}

	// 3. notifications/progress emitted during mq_wait_batch
	var notifs []string
	ctx := WithNotificationSink(context.Background(), func(raw []byte) {
		notifs = append(notifs, string(raw))
	})
	waitRaw, _, _, _, _ := srv.HandleMessage(ctx, []byte(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"mq_wait_batch","arguments":{"repo":"acme/app"},"_meta":{"progressToken":"tok-9"}}}`))
	if strings.Contains(string(waitRaw), `"isError":true`) || !strings.Contains(string(waitRaw), `"MERGED"`) {
		t.Fatalf("mq_wait_batch failed: %s", string(waitRaw))
	}
	if len(notifs) != 2 || !strings.Contains(notifs[0], `"notifications/progress"`) || !strings.Contains(notifs[0], `"tok-9"`) {
		t.Fatalf("expected 2 progress notifications with token tok-9, got %+v", notifs)
	}

	// 4. mq_hold_pr, mq_unhold_pr, mq_dequeue_pr, mq_list_stacks
	for _, call := range []string{
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"mq_hold_pr","arguments":{"repo":"acme/app","pr":15}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"mq_unhold_pr","arguments":{"repo":"acme/app","pr":15}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"mq_dequeue_pr","arguments":{"repo":"acme/app","pr":15,"reason":"author request"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"mq_list_stacks","arguments":{"repo":"acme/app"}}}`,
	} {
		raw, _, _, _, _ := srv.HandleMessage(context.Background(), []byte(call))
		var resp map[string]any
		if err := json.Unmarshal(raw, &resp); err != nil || resp["error"] != nil {
			t.Fatalf("call %s failed: %s", call, string(raw))
		}
	}
	if fb.heldPR != 15 || fb.unheldPR != 15 || fb.dequeuedPR != 15 {
		t.Fatalf("unexpected recorded hold/unhold/dequeue calls: hold=%d unhold=%d dequeue=%d", fb.heldPR, fb.unheldPR, fb.dequeuedPR)
	}
}
