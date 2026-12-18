package devin_test

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/demuxer"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/devin"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

// TestCompleteFirstTurnReportsNoSession covers the opening of a conversation:
// Devin names its sessions itself and print mode does not document returning
// the name, so the adapter resumes nothing and reports no id instead of
// inventing one.
func TestCompleteFirstTurnReportsNoSession(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	bin := testfake.Install(t, dir, "devin", testfake.Spec{Stdout: "hi\n", RecordArgsTo: argsFile})

	resp, err := devin.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Prompt: "hello"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.SessionID != "" || resp.SessionResumed {
		t.Fatalf("session = (%q, %v), want none: the CLI assigns its own id and does not print it",
			resp.SessionID, resp.SessionResumed)
	}
	if args := readLines(t, argsFile); slices.Contains(args, "-r") {
		t.Fatalf("args = %q, want no resume on a first turn", args)
	}
}

// TestCompleteResumesTheSessionItWasGiven covers the continuation: the id the
// harness holds is passed to -r and reported back untouched.
func TestCompleteResumesTheSessionItWasGiven(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	bin := testfake.Install(t, dir, "devin", testfake.Spec{Stdout: "continued\n", RecordArgsTo: argsFile})

	resp, err := devin.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Prompt:    "next turn",
		SessionID: "brisk-otter",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.SessionID != "brisk-otter" || !resp.SessionResumed {
		t.Fatalf("session = (%q, %v), want the resumed id", resp.SessionID, resp.SessionResumed)
	}

	args := readLines(t, argsFile)
	i := slices.Index(args, "-r")
	if i < 0 || i+1 >= len(args) || args[i+1] != "brisk-otter" {
		t.Fatalf("args = %q, want -r brisk-otter", args)
	}
	if last := args[len(args)-1]; last != "next turn" {
		t.Fatalf("args = %q, want the prompt last after --", args)
	}
}

// TestCompleteIgnoresBlankSession proves a whitespace-only id is not a
// session: it never reaches argv and is not reported as resumed.
func TestCompleteIgnoresBlankSession(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	bin := testfake.Install(t, dir, "devin", testfake.Spec{RecordArgsTo: argsFile})

	resp, err := devin.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Prompt:    "hello",
		SessionID: "   ",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.SessionID != "" || resp.SessionResumed {
		t.Fatalf("session = (%q, %v), want none", resp.SessionID, resp.SessionResumed)
	}
	if args := readLines(t, argsFile); slices.Contains(args, "-r") {
		t.Fatalf("args = %q, want no resume for a blank id", args)
	}
}

// TestCompleteDemuxesLiveOutput proves the existing demuxer reads the Devin
// stream: the live writer receives the formatted timeline, not the raw text.
func TestCompleteDemuxesLiveOutput(t *testing.T) {
	bin := testfake.Install(t, t.TempDir(), "devin", testfake.Spec{
		Stdout: "Running: go test ./...\nplain answer\n",
	})

	var live bytes.Buffer
	dm := demuxer.New(&live)
	if _, err := devin.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Prompt:     "hello",
		LiveWriter: dm,
	}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	dm.Flush()

	const want = "  • Running: go test ./...\n  plain answer\n"
	if live.String() != want {
		t.Fatalf("live output = %q, want %q", live.String(), want)
	}
}

// TestCompleteDoesNotTypeRateLimitFromText proves the adapter never turns free
// text into the typed signal: print mode exposes no HTTP status, so a 429 in
// stdout or stderr stays an ambiguous failure and is not retried on a guess.
func TestCompleteDoesNotTypeRateLimitFromText(t *testing.T) {
	cases := map[string]testfake.Spec{
		"stderr": {Stderr: "429 Too Many Requests\n", ExitCode: 1},
		"stdout": {Stdout: "Rate limit exceeded: capacity for this model\n", ExitCode: 1},
	}
	for name, spec := range cases {
		t.Run(name, func(t *testing.T) {
			bin := testfake.Install(t, t.TempDir(), "devin", spec)

			_, err := devin.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Prompt: "hello"})
			if err == nil {
				t.Fatal("expected an error from the failing binary")
			}
			if limit, ok := run_flow.RateLimitOf(err); ok {
				t.Fatalf("typed rate limit %+v from unproven text; Devin print mode exposes no HTTP status", limit)
			}
			if !strings.Contains(err.Error(), "devin:") {
				t.Fatalf("error = %v, want the devin prefix", err)
			}
		})
	}
}
