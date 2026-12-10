package antigravity

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestLiveAgySessionAndStreaming(t *testing.T) {
	if os.Getenv("PANDORX_LIVE_AGY") != "1" {
		t.Skip("set PANDORX_LIVE_AGY=1 to run live agy T4 smoke verification")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	p := New()

	var live1 bytes.Buffer
	res1, err := p.Complete(ctx, run_flow.ProviderRequest{
		Prompt:     "Reply with exactly one word: ALPHA",
		LiveWriter: &live1,
	})
	if err != nil {
		t.Fatalf("turn 1 complete: %v", err)
	}
	t.Logf("TURN 1: session=%q tokens_in=%d tokens_out=%d live_bytes=%d output=%q",
		res1.SessionID, res1.TokensIn, res1.TokensOut, live1.Len(), res1.Output)
	if res1.SessionID == "" {
		t.Fatal("expected non-empty SessionID from turn 1")
	}
	if live1.Len() == 0 {
		t.Fatal("expected live streaming bytes on turn 1")
	}

	var live2 bytes.Buffer
	res2, err := p.Complete(ctx, run_flow.ProviderRequest{
		Prompt:     "What single word did you reply in the previous turn? Reply with only that word.",
		SessionID:  res1.SessionID,
		LiveWriter: &live2,
	})
	if err != nil {
		t.Fatalf("turn 2 complete: %v", err)
	}
	t.Logf("TURN 2: session=%q tokens_in=%d tokens_out=%d live_bytes=%d output=%q",
		res2.SessionID, res2.TokensIn, res2.TokensOut, live2.Len(), res2.Output)
	if !strings.Contains(strings.ToUpper(res2.Output), "ALPHA") {
		t.Fatalf("expected resumed session to remember ALPHA, got %q", res2.Output)
	}
}
