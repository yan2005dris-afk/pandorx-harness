package junie

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

func readFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/json_stream_26.11.4.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestParseStreamTakesResultSessionAndUsage(t *testing.T) {
	resp, err := parseStream(readFixture(t), "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resp.Output, "PONG") {
		t.Fatalf("output = %q", resp.Output)
	}
	if resp.SessionID != "session-261204-134107-1ahc" || resp.SessionResumed {
		t.Fatalf("session = %q resumed=%t", resp.SessionID, resp.SessionResumed)
	}
	if resp.TokensIn != 3076 || resp.TokensOut != 1254 || resp.CostUSD != 0 {
		t.Fatalf("usage = in %d out %d cost %v", resp.TokensIn, resp.TokensOut, resp.CostUSD)
	}
	for name, m := range map[string]*bool{"in": resp.TokensInMeasured, "out": resp.TokensOutMeasured, "cost": resp.CostMeasured} {
		if m == nil || !*m {
			t.Fatalf("%s must be measured: llmUsage reports it", name)
		}
	}
}

func TestParseStreamReportsAFailedRunAndAMissingResult(t *testing.T) {
	failed := `{"type":"session","sessionId":"s1"}` + "\n" + `{"type":"result","result":"boom","status":"failed"}` + "\n"
	if _, err := parseStream(failed, ""); err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("err = %v, want the failed status", err)
	}
	if _, err := parseStream(`{"type":"step","name":"x"}`+"\n", ""); err == nil {
		t.Fatal("a stream without a result event must be an error")
	}
}

func TestStreamWriterShowsStepsAsTheyArrive(t *testing.T) {
	var out strings.Builder
	w := newStreamWriter(&out)
	lines := strings.SplitAfter(readFixture(t), "\n")
	for _, line := range lines {
		_, _ = w.Write([]byte(line))
		if strings.Contains(line, `"name":"printf PONG"`) && !strings.Contains(out.String(), "printf PONG") {
			t.Fatalf("the step must be visible as soon as its line arrives:\n%s", out.String())
		}
	}
	w.Flush()
	got := out.String()
	for _, want := range []string{"session-261204-134107-1ahc", "printf PONG", "TASK RESULT"} {
		if !strings.Contains(got, want) {
			t.Fatalf("live output misses %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, `{"type"`) {
		t.Fatalf("raw JSON must not reach the live view:\n%s", got)
	}
}

func TestCompleteStreamsJunieActivityIntoTheLiveWriter(t *testing.T) {
	dir := t.TempDir()
	argsFile := dir + "/args.txt"
	bin := testfake.Install(t, dir, "junie", testfake.Spec{RecordArgsTo: argsFile, Stdout: readFixture(t)})
	p := NewWithConfig("")
	p.BinaryPath = bin
	var live strings.Builder
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: ProviderName, Model: "junie/gpt-6-luna", Prompt: "reply PONG",
		WorkspaceDir: t.TempDir(), LiveWriter: &live,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resp.Output, "PONG") || resp.TokensOut != 1254 {
		t.Fatalf("resp = %+v", resp)
	}
	args, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(args), "json-stream") {
		t.Fatalf("args = %s, want --output-format json-stream", args)
	}
	if got := live.String(); !strings.Contains(got, "▸ printf PONG") || strings.Contains(got, `{"type"`) {
		t.Fatalf("live = %q", got)
	}
}

func TestStreamWriterDropsPlainText(t *testing.T) {
	var out strings.Builder
	w := newStreamWriter(&out)
	_, _ = w.Write([]byte("Project is not trusted.\ncredential-marker\n"))
	w.Flush()
	if out.Len() != 0 {
		t.Fatalf("plain text reached the live view: %q", out.String())
	}
}
