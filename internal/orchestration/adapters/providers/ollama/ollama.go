// Package ollama implements the run_flow.Provider and run_flow.WorkspaceReader
// adapter for local Ollama instances, supporting both direct HTTP chat completions
// (via POST /api/chat) and workspace file editing via `aider --model ollama_chat/<model>`.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/textutil"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

const (
	// ProviderName is the canonical identifier of the Ollama provider.
	ProviderName = "ollama"

	// defaultModel is the default local coding model.
	defaultModel = "qwen2.5-coder:7b"

	// defaultBaseURL is the default local Ollama HTTP endpoint.
	defaultBaseURL = "http://127.0.0.1:11434"
)

var (
	_ run_flow.Provider        = (*Provider)(nil)
	_ run_flow.WorkspaceReader = (*Provider)(nil)
)

// Runner runs a CLI spec and returns Result or error.
type Runner func(ctx context.Context, spec cliexec.Spec) (cliexec.Result, error)

// Provider implements run_flow.Provider and run_flow.WorkspaceReader for Ollama.
type Provider struct {
	BaseURL    string
	Mode       string // "cli" or "api"; empty auto-detects: workspace mutating with aider -> cli, else api
	HTTPClient *http.Client
	Runner     Runner
	ExtraEnv   []string
	Timeout    time.Duration
}

// New returns a new Ollama provider with sensible defaults.
func New() *Provider {
	return &Provider{
		BaseURL: defaultBaseURL,
		HTTPClient: &http.Client{
			Timeout: 5 * time.Minute,
		},
		Runner: cliexec.Run,
	}
}

// NewWithConfig returns a new Ollama provider configured with an explicit transport mode.
func NewWithConfig(mode string) *Provider {
	p := New()
	p.Mode = strings.ToLower(strings.TrimSpace(mode))
	return p
}

// Name returns the canonical name of the provider.
func (p *Provider) Name() string {
	return ProviderName
}

// ReadsWorkspace reports true because in workspace-editing mode (via aider),
// the provider interacts directly with the files in the workspace.
func (p *Provider) ReadsWorkspace() bool {
	return true
}

// CountChangedLines estimates lines changed by a response.
func (p *Provider) CountChangedLines(original, corrected string) int {
	return textutil.CountChangedLines(original, corrected)
}

// baseURL returns the effective Ollama base URL.
func (p *Provider) baseURL() string {
	if p.BaseURL != "" {
		return strings.TrimRight(p.BaseURL, "/")
	}
	if host := os.Getenv("OLLAMA_HOST"); host != "" {
		if !strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") {
			return "http://" + strings.TrimRight(host, "/")
		}
		return strings.TrimRight(host, "/")
	}
	return defaultBaseURL
}

func (p *Provider) client() *http.Client {
	if p.HTTPClient != nil {
		return p.HTTPClient
	}
	return &http.Client{Timeout: 5 * time.Minute}
}

func (p *Provider) runner() Runner {
	if p.Runner != nil {
		return p.Runner
	}
	return cliexec.Run
}

// Complete executes a prompt against Ollama. If the request provides a workspace directory
// and mode is not forced to "api", it attempts to use aider for workspace editing.
// Otherwise, it issues a direct HTTP request to /api/chat.
func (p *Provider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = defaultModel
	}

	mode := strings.ToLower(strings.TrimSpace(p.Mode))
	_, errAider := exec.LookPath("aider")
	hasAider := errAider == nil

	// Workspace editing mode via aider: when workspace is provided, mode != "api", and aider is available.
	if req.WorkspaceDir != "" && mode != "api" && (hasAider || mode == "cli") {
		return p.completeAider(ctx, req, model)
	}

	return p.completeHTTP(ctx, req, model)
}

// completeAider runs aider CLI in the workspace directory.
func (p *Provider) completeAider(ctx context.Context, req run_flow.ProviderRequest, model string) (run_flow.ProviderResponse, error) {
	start := time.Now()

	materialized, err := materializeCapabilities(req.WorkspaceDir, req.CapabilityRecords)
	if err != nil {
		return run_flow.ProviderResponse{}, err
	}
	defer func() { _ = materialized.Cleanup() }()

	// Aider uses model prefix ollama_chat/<model> for Ollama.
	aiderModel := model
	if !strings.HasPrefix(aiderModel, "ollama_chat/") && !strings.HasPrefix(aiderModel, "ollama/") {
		aiderModel = "ollama_chat/" + aiderModel
	}

	args := []string{
		"--model", aiderModel,
		"--edit-format", "diff",
		"--no-git",
		"--yes-always",
		"--no-auto-commits",
		"--no-show-model-warnings",
		"--no-detect-urls",
		"--message", req.Prompt,
	}
	args = append(args, materialized.Args...)

	spec := cliexec.Spec{
		Bin:     "aider",
		Args:    args,
		Dir:     req.WorkspaceDir,
		Env:     p.ExtraEnv,
		Timeout: p.Timeout,
	}

	res, err := p.runner()(ctx, spec)
	if err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("ollama aider: %w", err)
	}

	out := strings.TrimSpace(res.Stdout)
	if out == "" && res.Stderr != "" {
		out = strings.TrimSpace(res.Stderr)
	}

	var findings []orchestration.Finding
	var findingsErr string
	if len(req.Lenses) > 0 {
		parsed, err := textutil.ParseFindingsForLenses(req.Lenses, out)
		if err != nil {
			findingsErr = err.Error()
		} else {
			findings = parsed
		}
	} else if req.Lens != "" {
		parsed, err := textutil.ParseFindings(req.Lens, out)
		if err != nil {
			findingsErr = err.Error()
		} else {
			findings = parsed
		}
	}

	return run_flow.ProviderResponse{
		Output:             out,
		DurationMs:         time.Since(start).Milliseconds(),
		CostUSD:            0.0, // Local inference has 0 USD cloud API cost
		Findings:           findings,
		FindingsParseError: findingsErr,
	}, nil
}

// chatRequest is the payload sent to Ollama's POST /api/chat.
type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// chatResponse is the response from Ollama's POST /api/chat.
type chatResponse struct {
	Model           string      `json:"model"`
	Message         chatMessage `json:"message"`
	Done            bool        `json:"done"`
	PromptEvalCount int         `json:"prompt_eval_count"`
	EvalCount       int         `json:"eval_count"`
	TotalDuration   int64       `json:"total_duration"`
}

// completeHTTP invokes Ollama's /api/chat endpoint directly.
//
// It cannot materialize capability records: the HTTP transport has no CLI
// configuration to write them into. A request that carries records is
// rejected with a typed error instead of silently dropping skills, MCP
// servers or the tool allowlist (ADR 0044 D6); the aider workspace path
// materializes them.
func (p *Provider) completeHTTP(ctx context.Context, req run_flow.ProviderRequest, model string) (run_flow.ProviderResponse, error) {
	start := time.Now()

	if req.CapabilityRecords != nil {
		return run_flow.ProviderResponse{}, &run_flow.ProviderFailure{
			Code:    run_flow.ProviderCapabilityUnavailable,
			Message: "ollama: the HTTP path cannot materialize capability records; use the aider workspace path",
		}
	}

	messages := make([]chatMessage, 0, len(req.History)+1)
	for _, turn := range req.History {
		messages = append(messages, chatMessage{
			Role:    turn.Role,
			Content: turn.Content,
		})
	}
	messages = append(messages, chatMessage{
		Role:    "user",
		Content: req.Prompt,
	})

	payload := chatRequest{
		Model:    model,
		Messages: messages,
		Stream:   false,
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("marshal ollama request: %w", err)
	}

	url := p.baseURL() + "/api/chat"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("create ollama request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.client().Do(httpReq)
	if err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("ollama chat request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return run_flow.ProviderResponse{}, fmt.Errorf("ollama chat error: status %s", resp.Status)
	}

	var chatResp chatResponse
	if err := json.NewDecoder(resp.Body).Decode(&chatResp); err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("decode ollama response: %w", err)
	}

	out := strings.TrimSpace(chatResp.Message.Content)
	var findings []orchestration.Finding
	var findingsErr string
	if len(req.Lenses) > 0 {
		parsed, err := textutil.ParseFindingsForLenses(req.Lenses, out)
		if err != nil {
			findingsErr = err.Error()
		} else {
			findings = parsed
		}
	} else if req.Lens != "" {
		parsed, err := textutil.ParseFindings(req.Lens, out)
		if err != nil {
			findingsErr = err.Error()
		} else {
			findings = parsed
		}
	}

	return run_flow.ProviderResponse{
		Output:             out,
		TokensIn:           chatResp.PromptEvalCount,
		TokensOut:          chatResp.EvalCount,
		DurationMs:         time.Since(start).Milliseconds(),
		CostUSD:            0.0,
		Findings:           findings,
		FindingsParseError: findingsErr,
	}, nil
}
