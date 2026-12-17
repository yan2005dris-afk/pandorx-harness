package minimax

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
	ProviderName = "minimax"
	// defaultModel is the model the adapter runs when the flow does not
	// name one. It is a model MiniMax still serves: the id that was here
	// before (`MiniMax-Text-01`) was retired, and the failure it caused
	// arrived at the provider, with a message nobody could act on.
	defaultModel = "MiniMax-M3"
	apiBaseURL   = "https://api.minimaxi.chat/v1/text/chatcompletion_v2"
)

// Provider implements run_flow.Provider using the MiniMax HTTP API.
var _ run_flow.Provider = (*Provider)(nil)

type Provider struct {
	APIKey     string
	BaseURL    string
	HTTPClient *http.Client
}

// NewProvider returns a new MiniMax provider with a 2-minute default timeout.
func NewProvider(apiKey string) *Provider {
	return &Provider{
		APIKey:  apiKey,
		BaseURL: apiBaseURL,
		HTTPClient: &http.Client{
			Timeout: 2 * time.Minute,
		},
	}
}

// Name satisfies run_flow.Provider.
func (p *Provider) Name() string {
	return ProviderName
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type miniMaxRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float32       `json:"temperature,omitempty"`
}

type miniMaxChoice struct {
	Message chatMessage `json:"message"`
}

type miniMaxUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type miniMaxResponse struct {
	Choices  []miniMaxChoice `json:"choices"`
	Usage    miniMaxUsage    `json:"usage"`
	BaseResp struct {
		StatusCode int    `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp"`
}

// Complete satisfies run_flow.Provider interface.
//
// MiniMax is a stateless HTTP API: it holds no session between calls. The
// thread of the conversation is kept by replaying the history of the
// previous turns in front of the current prompt.
func (p *Provider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	if p.APIKey == "" {
		return run_flow.ProviderResponse{
			StopReason: "auth_error: MINIMAX_API_KEY is not configured",
		}, fmt.Errorf("minimax: api key is required")
	}

	targetModel := req.Model
	if targetModel == "" {
		targetModel = defaultModel
	}

	payload := miniMaxRequest{
		Model:       targetModel,
		Messages:    conversation(req.History, req.Prompt),
		Temperature: 0.1,
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("minimax marshal error: %w", err)
	}

	url := p.BaseURL
	if url == "" {
		url = apiBaseURL
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("minimax request creation error: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.APIKey)

	start := time.Now()
	resp, err := p.HTTPClient.Do(httpReq)
	duration := time.Since(start)

	if err != nil {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
			StopReason: fmt.Sprintf("network_error: %v", err),
		}, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
		}, fmt.Errorf("minimax read error: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		cause := fmt.Errorf("minimax API HTTP %d: %s", resp.StatusCode, string(respBytes))
		response := run_flow.ProviderResponse{DurationMs: duration.Milliseconds(), StopReason: fmt.Sprintf("api_error_%d", resp.StatusCode)}
		if resp.StatusCode == http.StatusTooManyRequests {
			limit := &run_flow.ProviderRateLimit{Provider: "minimax", Model: targetModel, BeforeEffect: true, Err: cause}
			limit.RetryAfter, limit.RetryAfterKnown = run_flow.ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now().UTC())
			return response, limit
		}
		return response, cause
	}

	var mmResp miniMaxResponse
	if err := json.Unmarshal(respBytes, &mmResp); err != nil {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
			StopReason: "parse_error",
		}, fmt.Errorf("minimax parse error: %w", err)
	}

	if mmResp.BaseResp.StatusCode != 0 && mmResp.BaseResp.StatusCode != 200 {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
			StopReason: fmt.Sprintf("api_error_%d", mmResp.BaseResp.StatusCode),
		}, fmt.Errorf("minimax API error (%d): %s", mmResp.BaseResp.StatusCode, mmResp.BaseResp.StatusMsg)
	}

	if len(mmResp.Choices) == 0 {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
			StopReason: "empty_choices",
		}, fmt.Errorf("minimax returned empty choices")
	}

	outputText := strings.TrimSpace(mmResp.Choices[0].Message.Content)
	cost := calculateCost(targetModel, mmResp.Usage.PromptTokens, mmResp.Usage.CompletionTokens)

	providerResp := run_flow.ProviderResponse{
		Output:     outputText,
		TokensIn:   mmResp.Usage.PromptTokens,
		TokensOut:  mmResp.Usage.CompletionTokens,
		CostUSD:    cost,
		DurationMs: duration.Milliseconds(),
	}

	if len(req.Lenses) > 0 {
		findings, parseErr := textutil.ParseFindingsForLenses(req.Lenses, outputText)
		if parseErr != nil {
			providerResp.FindingsParseError = parseErr.Error()
		} else {
			providerResp.Findings = findings
		}
	} else if req.Lens != "" {
		findings, parseErr := textutil.ParseFindings(req.Lens, outputText)
		if parseErr != nil {
			providerResp.FindingsParseError = parseErr.Error()
		} else {
			providerResp.Findings = findings
		}
	}

	return providerResp, nil
}

// conversation builds the message list of a turn: the turns that came before
// it, in order, followed by the current prompt as the last user turn.
//
// The role of a turn is the role the harness recorded. Anything that is not
// an assistant turn is a user turn: MiniMax only knows these two roles.
func conversation(history []run_flow.Turn, prompt string) []chatMessage {
	messages := make([]chatMessage, 0, len(history)+1)
	for _, turn := range history {
		messages = append(messages, chatMessage{Role: messageRole(turn.Role), Content: turn.Content})
	}
	return append(messages, chatMessage{Role: "user", Content: prompt})
}

// messageRole maps a harness role onto the role MiniMax expects.
func messageRole(role string) string {
	if role == "assistant" {
		return "assistant"
	}
	return "user"
}

// CountChangedLines satisfies run_flow.Provider interface.
func (p *Provider) CountChangedLines(original, corrected string) int {
	return textutil.CountChangedLines(original, corrected)
}

func calculateCost(model string, inTokens, outTokens int) float64 {
	// Approximate pricing based on MiniMax text models
	inRate := 0.20 / 1_000_000.0
	outRate := 1.10 / 1_000_000.0
	if strings.Contains(strings.ToLower(model), "abab") {
		inRate = 0.10 / 1_000_000.0
		outRate = 0.20 / 1_000_000.0
	}
	return (float64(inTokens) * inRate) + (float64(outTokens) * outRate)
}
