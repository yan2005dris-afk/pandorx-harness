package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/textutil"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	ProviderName = "gemini"
	defaultModel = "gemini-2.5-flash"
	apiBaseURL   = "https://generativelanguage.googleapis.com/v1beta/models"
)

// ExecutionStrategy defines the algorithm used to execute requests (e.g. HTTP API or CLI).
type ExecutionStrategy interface {
	Execute(ctx context.Context, model string, prompt string, history []run_flow.Turn) (run_flow.ProviderResponse, error)
}

// HTTPAPIStrategy implements direct API calls to the Google Gemini REST API.
type HTTPAPIStrategy struct {
	APIKey     string
	HTTPClient *http.Client
}

// NewHTTPAPIStrategy returns a new REST strategy with a 2-minute default timeout.
func NewHTTPAPIStrategy(apiKey string) *HTTPAPIStrategy {
	return &HTTPAPIStrategy{
		APIKey: apiKey,
		HTTPClient: &http.Client{
			Timeout: 2 * time.Minute,
		},
	}
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	Contents []geminiContent `json:"contents"`
}

type geminiCandidate struct {
	Content struct {
		Parts []geminiPart `json:"parts"`
	} `json:"content"`
	FinishReason string `json:"finishReason"`
}

type geminiUsageMetadata struct {
	PromptTokenCount     int `json:"promptTokenCount"`
	CandidatesTokenCount int `json:"candidatesTokenCount"`
	TotalTokenCount      int `json:"totalTokenCount"`
}

type geminiResponse struct {
	Candidates    []geminiCandidate   `json:"candidates"`
	UsageMetadata geminiUsageMetadata `json:"usageMetadata"`
	Error         *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (s *HTTPAPIStrategy) Execute(ctx context.Context, model string, prompt string, history []run_flow.Turn) (run_flow.ProviderResponse, error) {
	if s.APIKey == "" {
		return run_flow.ProviderResponse{
			StopReason: "auth_error: GEMINI_API_KEY is not configured",
		}, fmt.Errorf("gemini: api key is required")
	}

	targetModel := model
	if targetModel == "" {
		targetModel = defaultModel
	}

	url := fmt.Sprintf("%s/%s:generateContent?key=%s", apiBaseURL, targetModel, s.APIKey)

	payload := geminiRequest{
		Contents: contents(history, prompt),
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	start := time.Now()
	resp, err := s.HTTPClient.Do(httpReq)
	duration := time.Since(start)

	if err != nil {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
			StopReason: fmt.Sprintf("network_error: %v", err),
		}, err
	}
	defer resp.Body.Close()

	respData, err := io.ReadAll(resp.Body)
	if err != nil {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
		}, fmt.Errorf("read response: %w", err)
	}

	var geminiResp geminiResponse
	if err := json.Unmarshal(respData, &geminiResp); err != nil {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
			StopReason: "parse_error",
		}, fmt.Errorf("unmarshal response: %w (body: %s)", err, string(respData))
	}

	if geminiResp.Error != nil {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
			StopReason: fmt.Sprintf("api_error_%d: %s", geminiResp.Error.Code, geminiResp.Error.Message),
		}, fmt.Errorf("gemini api error: %s", geminiResp.Error.Message)
	}

	var outputText string
	if len(geminiResp.Candidates) > 0 && len(geminiResp.Candidates[0].Content.Parts) > 0 {
		outputText = geminiResp.Candidates[0].Content.Parts[0].Text
	}

	tokensIn := geminiResp.UsageMetadata.PromptTokenCount
	tokensOut := geminiResp.UsageMetadata.CandidatesTokenCount
	cost := calculateCost(targetModel, tokensIn, tokensOut)

	return run_flow.ProviderResponse{
		Output:     outputText,
		TokensIn:   tokensIn,
		TokensOut:  tokensOut,
		CostUSD:    cost,
		DurationMs: duration.Milliseconds(),
	}, nil
}

// contents builds the content list of a turn: the turns that came before it,
// in order, followed by the current prompt.
//
// Gemini names the assistant turn "model"; every other turn is a user turn.
// The role of the closing turn is spelled out only when the thread is
// replayed: without a history the payload stays exactly what it was.
func contents(history []run_flow.Turn, prompt string) []geminiContent {
	out := make([]geminiContent, 0, len(history)+1)
	for _, turn := range history {
		out = append(out, geminiContent{
			Role:  contentRole(turn.Role),
			Parts: []geminiPart{{Text: turn.Content}},
		})
	}
	closing := geminiContent{Parts: []geminiPart{{Text: prompt}}}
	if len(history) > 0 {
		closing.Role = "user"
	}
	return append(out, closing)
}

// contentRole maps a harness role onto the role Gemini expects.
func contentRole(role string) string {
	if role == "assistant" {
		return "model"
	}
	return "user"
}

func calculateCost(model string, inTokens, outTokens int) float64 {
	// Approximate pricing based on Gemini 2.5 Flash / Pro
	inRate := 0.10 / 1_000_000.0  // $0.10 / M tokens
	outRate := 0.40 / 1_000_000.0 // $0.40 / M tokens
	if strings.Contains(model, "pro") {
		inRate = 1.25 / 1_000_000.0
		outRate = 5.00 / 1_000_000.0
	}
	return (float64(inTokens) * inRate) + (float64(outTokens) * outRate)
}

var _ run_flow.Provider = (*Provider)(nil)

// Provider implements run_flow.Provider using the Strategy pattern.
type Provider struct {
	strategy ExecutionStrategy
}

// New creates a Provider with an explicit ExecutionStrategy.
func New(strategy ExecutionStrategy) *Provider {
	return &Provider{strategy: strategy}
}

// Name satisfies run_flow.Provider.
func (p *Provider) Name() string {
	return ProviderName
}

// Complete executes the turn via the active strategy.
//
// Gemini is a stateless HTTP API: it holds no session between calls. The
// thread of the conversation is kept by replaying the history of the
// previous turns in front of the current prompt.
func (p *Provider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	resp, err := p.strategy.Execute(ctx, req.Model, req.Prompt, req.History)
	if err != nil {
		return resp, err
	}

	// If step was a reviewer lens, parse findings
	if len(req.Lenses) > 0 {
		findings, parseErr := textutil.ParseFindingsForLenses(req.Lenses, resp.Output)
		if parseErr != nil {
			resp.FindingsParseError = parseErr.Error()
		} else {
			resp.Findings = findings
		}
	} else if req.Lens != "" {
		findings, parseErr := textutil.ParseFindings(req.Lens, resp.Output)
		if parseErr != nil {
			resp.FindingsParseError = parseErr.Error()
		} else {
			resp.Findings = findings
		}
	}

	return resp, nil
}

// CountChangedLines counts lines modified in bounded correction.
func (p *Provider) CountChangedLines(original, corrected string) int {
	return textutil.CountChangedLines(original, corrected)
}
