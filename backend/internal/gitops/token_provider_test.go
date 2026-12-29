package gitops

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
)

func TestExecBuilderDynamicTokenProvider(t *testing.T) {
	ctx := context.Background()

	// 1. Static fallback when TokenProvider is nil.
	b := NewExecBuilder(t.TempDir(), "https://github.com", "static-tok")
	hdr, hasAuth, err := b.gitBasicAuthHeader(ctx)
	wantStatic := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:static-tok"))
	if err != nil || !hasAuth || hdr != wantStatic {
		t.Fatalf("static fallback mismatch: hdr=%q hasAuth=%v err=%v", hdr, hasAuth, err)
	}

	// 2. Dynamic TokenProvider overrides static token and reflects rotated values.
	tokens := []string{"ghs_rotated_1", "ghs_rotated_2"}
	idx := 0
	b.WithTokenProvider(func(context.Context) (string, error) {
		tok := tokens[idx]
		idx++
		return tok, nil
	})
	for i, wantTok := range tokens {
		got, ok, err := b.gitBasicAuthHeader(ctx)
		want := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+wantTok))
		if err != nil || !ok || got != want {
			t.Fatalf("call %d mismatch: got=%q ok=%v err=%v want=%q", i, got, ok, err, want)
		}
	}

	// 3. Provider errors propagate cleanly.
	b.WithTokenProvider(func(context.Context) (string, error) {
		return "", errors.New("app token exchange failed")
	})
	if _, _, err := b.gitBasicAuthHeader(ctx); err == nil {
		t.Fatal("expected error from failing TokenProvider")
	}
}
