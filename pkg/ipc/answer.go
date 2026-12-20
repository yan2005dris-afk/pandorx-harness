package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// ErrNoLiveSession reports a request sent while no subscription is accepted:
// the broker only answers requests of a live subscription.
var ErrNoLiveSession = errors.New("ipc: no live subscription")

// RPCFailure is a JSON-RPC error returned by the broker. Data carries its
// stable application code (for example invalid_answer or not_respondable).
type RPCFailure struct {
	Code    int
	Message string
	Data    any
}

// Error names the code and the message.
func (e *RPCFailure) Error() string {
	return fmt.Sprintf("ipc: broker error %d (%s): %v", e.Code, e.Message, e.Data)
}

// AppCode returns the stable application code the broker attached to the
// failure (for example task_not_found, invalid_params or unauthorized), or ""
// when the broker sent none.
func (e *RPCFailure) AppCode() string {
	data, ok := e.Data.(map[string]any)
	if !ok {
		return ""
	}
	body, ok := data["error"].(map[string]any)
	if !ok {
		return ""
	}
	code, _ := body["code"].(string)
	return code
}

// QuestionOption is one choice of a checkpoint question.
type QuestionOption struct {
	Label       string `json:"label"`
	Recommended bool   `json:"recommended,omitempty"`
}

// Checkpoint is the current human checkpoint of the followed Job. The question
// is only sent by the broker that owns the database, never read from it.
type Checkpoint struct {
	Protocol    string           `json:"protocol"`
	Version     int              `json:"version"`
	Type        string           `json:"type"`
	RequestID   string           `json:"request_id"`
	JobID       string           `json:"job_id"`
	State       string           `json:"state"`
	Question    string           `json:"question,omitempty"`
	Options     []QuestionOption `json:"options,omitempty"`
	MultiSelect bool             `json:"multi_select,omitempty"`
}

// AnswerAccepted is the broker's acceptance of a checkpoint answer. It is an
// acceptance, not a confirmed transition: the Job may still be resuming.
type AnswerAccepted struct {
	Protocol        string `json:"protocol"`
	Version         int    `json:"version"`
	Type            string `json:"type"`
	RequestID       string `json:"request_id"`
	JobID           string `json:"job_id"`
	AlreadyAnswered bool   `json:"already_answered,omitempty"`
	JobState        string `json:"job_state,omitempty"`
	RunnerStatus    string `json:"runner_status,omitempty"`
}

// request sends one protocol request over the live subscription and returns
// its raw result, or the broker's typed error.
func (c *jobSubscriptionClient) request(ctx context.Context, method, kind string, params jobProtocolParams) (any, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	c.liveMu.Lock()
	live := c.live
	c.liveMu.Unlock()
	if live == nil {
		return nil, "", ErrNoLiveSession
	}
	requestID := kind + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	params.Protocol, params.Version, params.Type = jobSubscriptionClientProtocol, 1, kind
	params.RequestID, params.JobID = requestID, c.JobID
	paramsBytes, err := json.Marshal(params)
	if err != nil {
		return nil, "", err
	}
	id, err := json.Marshal(requestID)
	if err != nil {
		return nil, "", err
	}
	frame, err := json.Marshal(jobRPCRequest{JSONRPC: "2.0", ID: id, Method: method, Params: paramsBytes})
	if err != nil {
		return nil, "", err
	}
	response, err := live.send(ctx, requestID, frame)
	if err != nil {
		return nil, "", err
	}
	if response.Error != nil {
		return nil, "", &RPCFailure{Code: response.Error.Code, Message: response.Error.Message, Data: response.Error.Data}
	}
	return response.Result, requestID, nil
}

// decodeResult projects a broker result into a typed contract.
func decodeResult(raw any, target any) error {
	payload, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, target)
}

// Checkpoint reads the current checkpoint of the followed Job.
func (c *jobSubscriptionClient) Checkpoint(ctx context.Context) (Checkpoint, error) {
	raw, requestID, err := c.request(ctx, "jobs/checkpoint", "checkpoint", jobProtocolParams{})
	if err != nil {
		return Checkpoint{}, err
	}
	var checkpoint Checkpoint
	if err := decodeResult(raw, &checkpoint); err != nil {
		return Checkpoint{}, err
	}
	if checkpoint.Type != "checkpoint" || checkpoint.RequestID != requestID || checkpoint.JobID != c.JobID {
		return Checkpoint{}, fmt.Errorf("ipc: invalid checkpoint response")
	}
	return checkpoint, nil
}

// Answer sends the human answer to the checkpoint of the followed Job over the
// live subscription. The broker applies it with its own database handle:
// Studio never opens the workspace database. A repeated answer is accepted
// with AlreadyAnswered.
func (c *jobSubscriptionClient) Answer(ctx context.Context, answer string, selections []string) (AnswerAccepted, error) {
	raw, requestID, err := c.request(ctx, "jobs/answer", "answer", jobProtocolParams{Answer: answer, Selections: selections})
	if err != nil {
		return AnswerAccepted{}, err
	}
	var accepted AnswerAccepted
	if err := decodeResult(raw, &accepted); err != nil {
		return AnswerAccepted{}, err
	}
	if accepted.Type != "answer_accepted" || accepted.RequestID != requestID || accepted.JobID != c.JobID {
		return AnswerAccepted{}, fmt.Errorf("ipc: invalid answer acceptance")
	}
	return accepted, nil
}

// Checkpoint reads the current checkpoint of the followed Job.
func (s *Session) Checkpoint(ctx context.Context) (Checkpoint, error) {
	return s.client.Checkpoint(ctx)
}

// Answer sends the human answer to the checkpoint of the followed Job. The
// broker applies it; the caller only receives its acceptance.
func (s *Session) Answer(ctx context.Context, answer string) (AnswerAccepted, error) {
	return s.client.Answer(ctx, answer, nil)
}

// AnswerSelections answers a multi-select checkpoint with the chosen options.
func (s *Session) AnswerSelections(ctx context.Context, selections []string) (AnswerAccepted, error) {
	return s.client.Answer(ctx, "", selections)
}
