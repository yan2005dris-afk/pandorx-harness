package opencode

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

func TestProviderCLIExecution(t *testing.T) {
	dir := t.TempDir()
	bin := testfake.Install(t, dir, "opencode", testfake.Spec{
		Stdout: `{"type":"text","sessionID":"ses_123","part":{"type":"text","text":"Hola desde OpenCode CLI"}}` + "\n" +
			`{"type":"step_finish","sessionID":"ses_123","part":{"cost":0,"tokens":{"input":12,"output":8}}}` + "\n",
	})

	p := NewWithBinary(bin)
	if p.Name() != ProviderName {
		t.Fatalf("Name() = %q, want %q", p.Name(), ProviderName)
	}
	if !p.ReadsWorkspace() {
		t.Fatal("ReadsWorkspace() = false, want true when CLI binary exists")
	}

	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:  "opencode/big-pickle",
		Prompt: "ping",
	})
	if err != nil {
		t.Fatalf("Complete CLI error: %v", err)
	}
	if resp.Output != "Hola desde OpenCode CLI" {
		t.Errorf("Output = %q, want %q", resp.Output, "Hola desde OpenCode CLI")
	}
	if resp.SessionID != "ses_123" {
		t.Errorf("SessionID = %q, want ses_123", resp.SessionID)
	}
	if resp.TokensIn != 12 || resp.TokensOut != 8 {
		t.Errorf("tokens = (%d, %d), want (12, 8)", resp.TokensIn, resp.TokensOut)
	}
}

func TestProviderAPIExecution(t *testing.T) {
	var seenAuth, seenModel string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		var payload openCodeAPIRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		seenModel = payload.Model
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "Respuesta desde Zen API"}}],
			"usage": {"prompt_tokens": 20, "completion_tokens": 10}
		}`))
	}))
	defer server.Close()

	p := NewWithConfig("sk-opencode-key", "api")
	p.BaseURL = server.URL
	p.HTTPClient = server.Client()

	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:  "opencode/big-pickle",
		Prompt: "hola",
	})
	if err != nil {
		t.Fatalf("Complete API error: %v", err)
	}
	if seenAuth != "Bearer sk-opencode-key" {
		t.Errorf("Authorization = %q, want Bearer sk-opencode-key", seenAuth)
	}
	if seenModel != "big-pickle" {
		t.Errorf("model = %q, want big-pickle", seenModel)
	}
	if resp.Output != "Respuesta desde Zen API" {
		t.Errorf("Output = %q, want Respuesta desde Zen API", resp.Output)
	}
	if resp.TokensIn != 20 || resp.TokensOut != 10 {
		t.Errorf("tokens = (%d, %d), want (20, 10)", resp.TokensIn, resp.TokensOut)
	}
}

func TestProviderAPIFailsWithoutKeyWhenBinaryMissing(t *testing.T) {
	p := NewWithConfig("", "api")
	p.BinaryPath = filepath.Join(t.TempDir(), "nonexistent-opencode")

	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:  "opencode/big-pickle",
		Prompt: "hola",
	})
	if err == nil || !strings.Contains(err.Error(), "api key is required") {
		t.Fatalf("expected api key error, got: %v", err)
	}
}

func TestProviderCLIExecutionMultiTurnNDJSONTokenAccounting(t *testing.T) {
	ndjson, err := os.ReadFile("testdata/captured_multistep.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	resp := parseCLIOutput(ndjson, "")
	if resp.Output != "PANDORX_STEP_ONEPANDORX_STEP_TWO" {
		t.Errorf("Output = %q, want captured response text", resp.Output)
	}
	if resp.TokensIn != 29932 {
		t.Errorf("TokensIn = %d, want 29,932 from the captured per-step input deltas", resp.TokensIn)
	}
	if resp.TokensOut != 19 {
		t.Errorf("TokensOut = %d, want 19 from the captured output events", resp.TokensOut)
	}
	if resp.CostUSD != 0 {
		t.Errorf("CostUSD = %f, want the captured zero cost", resp.CostUSD)
	}
}

func TestParseCLIOutputMarksReportedZeroAsMeasured(t *testing.T) {
	resp := parseCLIOutput([]byte(`{"output":"ok","usage":{"inputTokens":0,"outputTokens":0,"cost":0}}`), "")
	if resp.TokensIn != 0 || resp.TokensOut != 0 || resp.CostUSD != 0 {
		t.Fatalf("usage = %+v", resp)
	}
	if resp.TokensInMeasured == nil || !*resp.TokensInMeasured || resp.TokensOutMeasured == nil || !*resp.TokensOutMeasured || resp.CostMeasured == nil || !*resp.CostMeasured {
		t.Fatalf("reported zeros must be marked measured: %+v", resp)
	}
}

func TestParseCLIOutputMarksMissingUsageUnmeasured(t *testing.T) {
	resp := parseCLIOutput([]byte(`{"output":"ok"}`), "")
	if resp.TokensInMeasured == nil || *resp.TokensInMeasured || resp.TokensOutMeasured == nil || *resp.TokensOutMeasured || resp.CostMeasured == nil || *resp.CostMeasured {
		t.Fatalf("missing usage must be marked unmeasured: %+v", resp)
	}
}

func TestOpenCodeProvider_CountChangedLines(t *testing.T) {
	p := New()
	if got := p.CountChangedLines("a\nb", "a\nb"); got != 0 {
		t.Errorf("CountChangedLines identical = %d, want 0", got)
	}
	if got := p.CountChangedLines("a\nb", "a\nb\nc\nd"); got != 2 {
		t.Errorf("CountChangedLines added = %d, want 2", got)
	}
	if got := p.CountChangedLines("alpha\nbeta", "alpha\ngamma"); got != 2 {
		t.Errorf("CountChangedLines same-size edit = %d, want 2", got)
	}
}
