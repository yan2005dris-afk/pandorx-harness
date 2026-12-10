package modelcatalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// TestTheAnthropicAPIAnswersWithItsModels proves that the API of a provider
// is asked and its answer is the list of models.
func TestTheAnthropicAPIAnswersWithItsModels(t *testing.T) {
	var seenKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenKey = r.Header.Get("x-api-key")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"claude-opus-4-8","display_name":"Claude Opus 4.8"},
			{"id":"claude-sonnet-4-6","display_name":"Claude Sonnet 4.6"}],"has_more":false}`))
	}))
	defer server.Close()

	lister := &Lister{HTTPClient: server.Client(), AnthropicURL: server.URL}

	models, source, err := lister.List(context.Background(), governance.AgentClaude, "sk-ant-test")
	if err != nil {
		t.Fatalf("the API did not answer: %v", err)
	}
	if seenKey != "sk-ant-test" {
		t.Errorf("the API got the key %q, want the one of the machine", seenKey)
	}
	if !source.Live {
		t.Error("the answer of the API is not marked as live")
	}
	if len(models) != 2 || models[0].ID != "claude-opus-4-8" {
		t.Fatalf("the API answered %v, want the two models it declares", models)
	}
	if models[0].DisplayName != "Claude Opus 4.8" {
		t.Errorf("the model came without its name: %q", models[0].DisplayName)
	}
}

// TestTheMiniMaxAPIAnswersWithItsModels proves that the API of MiniMax is
// asked in the dialect it speaks.
func TestTheMiniMaxAPIAnswersWithItsModels(t *testing.T) {
	var seenAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"object":"list","data":[{"id":"MiniMax-M3","object":"model"},
			{"id":"MiniMax-M2.7-highspeed","object":"model"}]}`))
	}))
	defer server.Close()

	lister := &Lister{HTTPClient: server.Client(), MiniMaxURL: server.URL}
	models, source, err := lister.List(context.Background(), governance.AgentMCode, "the-key")
	if err != nil {
		t.Fatalf("the API did not answer: %v", err)
	}
	if seenAuth != "Bearer the-key" {
		t.Errorf("the API got the authorization %q", seenAuth)
	}
	if !source.Live || source.ID != SourceMiniMax {
		t.Errorf("the answer of the API is %+v", source)
	}
	if len(models) != 2 || models[1].ID != "MiniMax-M2.7-highspeed" {
		t.Fatalf("the API answered %v", models)
	}
}

// TestTheAntigravityCLIAnswersWithItsModels proves that the agent is asked
// when it knows its models.
//
// The agent answers with a line per model and announces what it is doing
// before: the announcement is not a model.
func TestTheAntigravityCLIAnswersWithItsModels(t *testing.T) {
	lister := &Lister{
		Runner: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name != "agy" || len(args) != 1 || args[0] != "models" {
				t.Fatalf("the agent was asked %q %v, want agy models", name, args)
			}
			return []byte("Fetching available models...\n" +
				"gemini-3.8-flash-high\tGemini 3.8 Flash (High)\n" +
				"claude-sonnet-4-6\tClaude Sonnet 4.6 (Thinking)\n"), nil
		},
	}

	models, source, err := lister.List(context.Background(), governance.AgentAntigravity, "")
	if err != nil {
		t.Fatalf("the agent did not answer: %v", err)
	}
	if !source.Live || source.ID != SourceAntigravity {
		t.Errorf("the answer of the agent is %+v", source)
	}
	if len(models) != 2 {
		t.Fatalf("the agent answered %v, want two models", models)
	}
	if models[0].ID != "gemini-3.8-flash-high" || models[0].DisplayName != "Gemini 3.8 Flash (High)" {
		t.Errorf("the first model is %+v", models[0])
	}
}

// TestTheCodexCacheAnswersWithItsVisibleModels proves that the list the
// Codex CLI keeps of the API it queries is read, and that the models it
// hides are not offered.
func TestTheCodexCacheAnswersWithItsVisibleModels(t *testing.T) {
	home := t.TempDir()
	codex := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codex, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `{"fetched_at":"2026-10-25T07:20:31Z","models":[
		{"slug":"gpt-6-luna","display_name":"GPT-6-Luna","visibility":"list"},
		{"slug":"gpt-5.6-terra","display_name":"GPT-5.6-Terra","visibility":"list"},
		{"slug":"gpt-reserve","display_name":"GPT-Reserve","visibility":"hide"}]}`
	if err := os.WriteFile(filepath.Join(codex, "models_cache.json"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	lister := &Lister{Home: home}
	models, source, err := lister.List(context.Background(), governance.AgentCodex, "")
	if err != nil {
		t.Fatalf("the cache did not answer: %v", err)
	}
	if !source.Live || source.ID != SourceCodex {
		t.Errorf("the answer of the cache is %+v", source)
	}
	if len(models) != 2 {
		t.Fatalf("the cache answered %v, want the two visible models", models)
	}
	for _, model := range models {
		if model.ID == "gpt-reserve" {
			t.Fatal("the cache offered a model the CLI hides")
		}
	}
}

// TestTheCodexHomeFollowsItsEnvironmentVariable proves that the cache is
// read where the CLI keeps it.
func TestTheCodexHomeFollowsItsEnvironmentVariable(t *testing.T) {
	home := t.TempDir()
	codex := filepath.Join(home, "elsewhere")
	if err := os.MkdirAll(codex, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `{"models":[{"slug":"gpt-6-luna","display_name":"GPT-6-Luna","visibility":"list"}]}`
	if err := os.WriteFile(filepath.Join(codex, "models_cache.json"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", codex)

	lister := &Lister{Home: home}
	models, _, err := lister.List(context.Background(), governance.AgentCodex, "")
	if err != nil {
		t.Fatalf("the cache did not answer: %v", err)
	}
	if len(models) != 1 || models[0].ID != "gpt-6-luna" {
		t.Fatalf("the cache answered %v", models)
	}
}

// TestASourceWithoutACredentialDoesNotAnswer proves that a query without a
// credential is not made: the key of the machine is the only one that travels.
func TestASourceWithoutACredentialDoesNotAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the API was asked without a credential")
	}))
	defer server.Close()

	lister := &Lister{HTTPClient: server.Client(), MiniMaxURL: server.URL}
	_, _, err := lister.List(context.Background(), governance.AgentMCode, "  ")
	if err == nil {
		t.Fatal("the query without a credential was made")
	}
	if !strings.Contains(err.Error(), "credential") {
		t.Errorf("the refusal does not say why: %v", err)
	}
}

// TestAnAgentWithoutASourceIsRefused proves that an agent nobody knows how
// to ask is refused, and not answered with an empty list.
func TestAnAgentWithoutASourceIsRefused(t *testing.T) {
	lister := &Lister{}
	_, _, err := lister.List(context.Background(), "nadie", "")
	if err == nil {
		t.Fatal("an agent without a source was answered")
	}
}

// TestTheCLIIsAskedWithADeadline proves that the query to the CLI of an agent
// has a deadline: an agent that does not answer cannot leave the screen
// waiting forever.
func TestTheCLIIsAskedWithADeadline(t *testing.T) {
	var deadline time.Time
	var hasDeadline bool
	lister := &Lister{
		Runner: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			deadline, hasDeadline = ctx.Deadline()
			return []byte("gemini-3.8-flash\tGemini 3.8 Flash\n"), nil
		},
	}
	if _, _, err := lister.List(context.Background(), governance.AgentAntigravity, ""); err != nil {
		t.Fatalf("the agent did not answer: %v", err)
	}
	if !hasDeadline {
		t.Fatal("the CLI was asked without a deadline")
	}
	if left := time.Until(deadline); left <= 0 || left > 30*time.Second {
		t.Errorf("the deadline of the query is in %v, want one inside 30 seconds", left)
	}
}

// TestTheQueryHasADeadlineEvenWithoutAClient proves that the client the
// adapter falls back to carries its own deadline.
func TestTheQueryHasADeadlineEvenWithoutAClient(t *testing.T) {
	lister := &Lister{}
	if lister.client().Timeout <= 0 {
		t.Fatal("the client of the query has no deadline")
	}
}

// TestThePaginationOfTheProviderIsFollowed proves that a provider that
// answers in pages is asked for all of them.
//
// A truncated list is a list that lies by omission, and this slice exists so
// that the list on screen is the list the account can use.
func TestThePaginationOfTheProviderIsFollowed(t *testing.T) {
	var pages int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("after_id") == "" {
			w.Write([]byte(`{"data":[{"id":"claude-opus-4-8"}],"has_more":true,"last_id":"page-2"}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"claude-sonnet-4-6"}],"has_more":false}`))
	}))
	defer server.Close()

	lister := &Lister{HTTPClient: server.Client(), AnthropicURL: server.URL}
	models, _, err := lister.List(context.Background(), governance.AgentClaude, "sk-ant-test")
	if err != nil {
		t.Fatalf("the API did not answer: %v", err)
	}
	if len(models) != 2 || models[1].ID != "claude-sonnet-4-6" {
		t.Fatalf("the API answered %v, want the models of the two pages", models)
	}
	if pages != 2 {
		t.Errorf("the API was asked %d times, want 2", pages)
	}
}

// TestTheCodexCacheHidesWhatTheCLIHides proves that a model the CLI does not
// list is not offered, whatever the word it uses to hide it.
func TestTheCodexCacheHidesWhatTheCLIHides(t *testing.T) {
	home := t.TempDir()
	codex := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codex, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `{"models":[
		{"slug":"gpt-6-luna","display_name":"GPT-6-Luna","visibility":"list"},
		{"slug":"gpt-secret","display_name":"GPT-Secret","visibility":"hidden"}]}`
	if err := os.WriteFile(filepath.Join(codex, "models_cache.json"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	lister := &Lister{Home: home}
	models, _, err := lister.List(context.Background(), governance.AgentCodex, "")
	if err != nil {
		t.Fatalf("the cache did not answer: %v", err)
	}
	if len(models) != 1 || models[0].ID != "gpt-6-luna" {
		t.Fatalf("the cache answered %v, want only the model the CLI lists", models)
	}
}

// TestASourceThatAnswersWithoutModelsDoesNotAnswer proves that a source that
// answers with nothing did not answer.
//
// An empty list that looks like the truth is worse than the catalog of
// pandorx with the reason said.
func TestASourceThatAnswersWithoutModelsDoesNotAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"object":"list","data":[]}`))
	}))
	defer server.Close()

	lister := &Lister{HTTPClient: server.Client(), MiniMaxURL: server.URL}
	models, _, err := lister.List(context.Background(), governance.AgentMCode, "the-key")
	if err == nil {
		t.Fatalf("the empty answer was taken as an answer: %v", models)
	}
	if !strings.Contains(err.Error(), "without models") {
		t.Errorf("the refusal does not say why: %v", err)
	}
}

// TestTheDeprecatedModelsAreNotOffered proves that a model that is on its
// way out is not offered.
//
// The provider says in the answer which lifecycle a model has, and asks to
// be told the alive ones.
func TestTheDeprecatedModelsAreNotOffered(t *testing.T) {
	var query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[
			{"id":"claude-opus-4-8","display_name":"Claude Opus 4.8","model_info":{"lifecycle":"active"}},
			{"id":"claude-3-5-haiku-20241022","display_name":"Claude Haiku 3.5","model_info":{"lifecycle":"deprecated"}},
			{"id":"claude-3-7-sonnet-20250219","display_name":"Claude Sonnet 3.7","model_info":{"lifecycle":"retired"}}]}`))
	}))
	defer server.Close()

	lister := &Lister{HTTPClient: server.Client(), AnthropicURL: server.URL}
	models, _, err := lister.List(context.Background(), governance.AgentClaude, "sk-ant-test")
	if err != nil {
		t.Fatalf("the API did not answer: %v", err)
	}
	if len(models) != 1 || models[0].ID != "claude-opus-4-8" {
		t.Fatalf("the API answered %v, want only the alive model", models)
	}
	if !strings.Contains(query, "lifecycle=active") {
		t.Errorf("the API was asked %q, want the alive models", query)
	}
}

// TestTheCommandThatLeavesAChildBehindDoesNotHoldTheScreen proves that a
// command whose child keeps the pipe open does not hold the screen.
//
// The command is killed when the deadline arrives, but its child can keep
// the pipe of the output open: the wait would not end until the child ends
// too.
func TestTheCommandThatLeavesAChildBehindDoesNotHoldTheScreen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the probe needs a POSIX shell")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := runCommand(ctx, "sh", "-c", "sleep 30 & wait")
	if err == nil {
		t.Fatal("the command that was killed did not fail")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("the command held the screen for %v, want it to give up on its deadline", elapsed)
	}
}

func TestTheOpenCodeCLIAnswersAndPrioritizesFreeModels(t *testing.T) {
	lister := &Lister{
		Runner: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name != "opencode" || len(args) < 1 || args[0] != "models" {
				t.Fatalf("unexpected CLI call: %s %v", name, args)
			}
			return []byte(
				"opencode/claude-sonnet-4\n" +
					"  cost: $3.00 / $15.00\n" +
					"opencode/big-pickle\n" +
					"  cost: $0.00 / $0.00\n" +
					"opencode/minimax-m2.5-free\n" +
					"  cost: $0.00 / $0.00\n",
			), nil
		},
	}

	models, source, err := lister.List(context.Background(), governance.AgentOpenCode, "")
	if err != nil {
		t.Fatalf("the OpenCode CLI did not answer: %v", err)
	}
	if !source.Live || source.ID != SourceOpenCodeCLI {
		t.Errorf("unexpected source: %+v", source)
	}
	if len(models) != 3 {
		t.Fatalf("got %d models, want 3: %v", len(models), models)
	}
	// Free models must be sorted before paid models and labeled (Gratis).
	if models[0].ID != "opencode/big-pickle" || !strings.Contains(models[0].DisplayName, "(Gratis)") {
		t.Errorf("models[0] = %+v, want free model first with (Gratis)", models[0])
	}
	if models[1].ID != "opencode/minimax-m2.5-free" || !strings.Contains(models[1].DisplayName, "(Gratis)") {
		t.Errorf("models[1] = %+v, want free model second with (Gratis)", models[1])
	}
	if models[2].ID != "opencode/claude-sonnet-4" {
		t.Errorf("models[2] = %+v, want paid model last", models[2])
	}
}

func TestTheOpenCodeAPIFallbackAnswersWhenCLIIsUnavailable(t *testing.T) {
	var seenAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"object":"list","data":[
			{"id":"opencode/claude-opus-4","display_name":"Claude Opus 4"},
			{"id":"opencode/big-pickle","display_name":"OpenCode Big Pickle"}
		]}`))
	}))
	defer server.Close()

	lister := &Lister{
		HTTPClient:  server.Client(),
		OpenCodeURL: server.URL,
		Runner: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return nil, os.ErrNotExist
		},
	}

	models, source, err := lister.List(context.Background(), governance.AgentOpenCode, "sk-opencode-zen")
	if err != nil {
		t.Fatalf("the OpenCode API fallback did not answer: %v", err)
	}
	if seenAuth != "Bearer sk-opencode-zen" {
		t.Errorf("seenAuth = %q, want Bearer sk-opencode-zen", seenAuth)
	}
	if !source.Live || source.ID != SourceOpenCodeAPI {
		t.Errorf("unexpected source: %+v", source)
	}
	if len(models) != 2 {
		t.Fatalf("got %d models, want 2: %v", len(models), models)
	}
	if models[0].ID != "opencode/big-pickle" || !strings.Contains(models[0].DisplayName, "(Gratis)") {
		t.Errorf("models[0] = %+v, want free model prioritized", models[0])
	}
}

// TestTheOllamaAPIAnswersWithItsModels proves that the local Ollama daemon
// is asked via /api/tags and its models are returned.
func TestTheOllamaAPIAnswersWithItsModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"models":[{"name":"qwen2.5-coder:7b"},{"name":"deepseek-coder:6.7b"}]}`))
	}))
	defer server.Close()

	lister := &Lister{
		HTTPClient: server.Client(),
		OllamaURL:  server.URL,
	}

	models, source, err := lister.List(context.Background(), governance.AgentOllama, "")
	if err != nil {
		t.Fatalf("the Ollama API did not answer: %v", err)
	}
	if source.ID != SourceOllama {
		t.Errorf("got source %q, want %q", source.ID, SourceOllama)
	}
	if len(models) != 2 || models[0].ID != "qwen2.5-coder:7b" || models[1].ID != "deepseek-coder:6.7b" {
		t.Fatalf("unexpected models: %+v", models)
	}
}

// TestTheOllamaFallbackAnswersWhenDaemonFails proves that if the HTTP query fails,
// it falls back to running the `ollama list` CLI command.
func TestTheOllamaFallbackAnswersWhenDaemonFails(t *testing.T) {
	runner := func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == "ollama" && len(args) == 1 && args[0] == "list" {
			return []byte("NAME               ID           SIZE   MODIFIED\nqwen2.5-coder:7b   dae161e27b0e 4.7 GB 2 hours ago\n"), nil
		}
		return nil, os.ErrNotExist
	}

	lister := &Lister{
		HTTPClient: &http.Client{Timeout: 10 * time.Millisecond},
		Runner:     runner,
		OllamaURL:  "http://127.0.0.1:54321", // non-existent server
	}

	models, source, err := lister.List(context.Background(), governance.AgentOllama, "")
	if err != nil {
		t.Fatalf("the Ollama fallback did not answer: %v", err)
	}
	if source.ID != SourceOllama {
		t.Errorf("got source %q, want %q", source.ID, SourceOllama)
	}
	if len(models) != 1 || models[0].ID != "qwen2.5-coder:7b" {
		t.Fatalf("unexpected models from fallback: %+v", models)
	}
}

func TestTheJunieCLIAnswersWithNormalizedModelsAfterBanner(t *testing.T) {
	var gotName string
	var gotArgs []string
	lister := &Lister{
		Runner: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			gotName = name
			gotArgs = append([]string(nil), args...)
			return []byte(
				"Junie 26.11.1 (4020.10) (pid=105510): log file: /home/user/.junie/logs/log.log\n" +
					`{"models":[{"id":"gemini-3.7-flash","displayName":"Gemini 3.7 Flash"},{"id":"junie-lite","displayName":"Junie Lite"}],"default":"gemini-3.7-flash"}`,
			), nil
		},
	}

	models, source, err := lister.List(context.Background(), governance.AgentJunie, "tok-junie")
	if err != nil {
		t.Fatalf("the Junie CLI did not answer: %v", err)
	}
	if gotName != "junie" || len(gotArgs) != 2 || gotArgs[0] != "--auth=tok-junie" || gotArgs[1] != "list-models" {
		t.Fatalf("unexpected CLI invocation: %s %v", gotName, gotArgs)
	}
	if !source.Live || source.ID != SourceJunie {
		t.Errorf("unexpected source: %+v", source)
	}
	if len(models) != 2 {
		t.Fatalf("got %d models, want 2: %+v", len(models), models)
	}
	if models[0].ID != "junie/gemini-3.7-flash" || models[0].DisplayName != "Junie Gemini 3.7 Flash" {
		t.Errorf("models[0] = %+v", models[0])
	}
	if models[1].ID != "junie/junie-lite" || models[1].DisplayName != "Junie Lite" {
		t.Errorf("models[1] = %+v", models[1])
	}
}
