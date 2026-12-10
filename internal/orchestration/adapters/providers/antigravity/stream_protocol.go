package antigravity

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

type promptMessage struct {
	Event   string `json:"event"`
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
}

func encodePrompt(prompt string) (string, error) {
	message := promptMessage{Event: "user"}
	message.Message.Content = prompt
	encoded, err := json.Marshal(message)
	if err != nil {
		return "", err
	}
	return string(encoded) + "\n", nil
}

type resultEnvelope struct {
	ConversationID string  `json:"conversation_id"`
	Status         string  `json:"status"`
	Response       *string `json:"response"`
	Usage          struct {
		InputTokens  *int `json:"input_tokens"`
		OutputTokens *int `json:"output_tokens"`
	} `json:"usage"`
}

func (r *resultEnvelope) isResult() bool {
	return r != nil && (r.Status != "" || r.Response != nil)
}

type outputEvent struct {
	Event      string          `json:"event"`
	Result     *resultEnvelope `json:"result"`
	StepUpdate struct {
		StepType  string `json:"step_type"`
		TextDelta string `json:"text_delta"`
	} `json:"step_update"`
}

// parseResult accepts both the current stream-json event sequence and the
// earlier single-object JSON envelope captured by supported agy versions.
// Plain-text output remains available for compatibility with older CLI builds.
func parseResult(output string) (*resultEnvelope, bool, error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return nil, false, nil
	}

	var direct resultEnvelope
	if err := json.Unmarshal([]byte(trimmed), &direct); err == nil && direct.isResult() {
		return &direct, true, nil
	}
	if !strings.HasPrefix(trimmed, "{") {
		return nil, false, nil
	}

	decoder := json.NewDecoder(strings.NewReader(output))
	var result *resultEnvelope
	sawEvent := false
	for {
		var event outputEvent
		err := decoder.Decode(&event)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, true, fmt.Errorf("antigravity: decode stream-json output: %w", err)
		}
		sawEvent = true
		if event.Event == "result" && event.Result.isResult() {
			result = event.Result
		}
	}
	if result != nil {
		return result, true, nil
	}
	if sawEvent {
		return nil, true, fmt.Errorf("antigravity: stream-json output ended without a result event")
	}
	return nil, false, nil
}
