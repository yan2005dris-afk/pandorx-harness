package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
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

// rpcOutcome is what the read loop hands to a waiting request: the raw frame
// or the error that ended the session.
type rpcOutcome struct {
	frame []byte
	err   error
}

// liveSession is one accepted connection: it writes requests and matches
// their responses by request id while the read loop keeps streaming events.
type liveSession struct {
	conn    net.Conn
	writeMu sync.Mutex
	mu      sync.Mutex
	pending map[string]chan rpcOutcome
	failed  error
}

func newLiveSession(conn net.Conn) *liveSession {
	return &liveSession{conn: conn, pending: map[string]chan rpcOutcome{}}
}

// send writes one request and waits for the response with its id or for the
// session to end. The caller owns ctx.
func (l *liveSession) send(ctx context.Context, id string, frame []byte) (*RPCResponse, error) {
	outcome := make(chan rpcOutcome, 1)
	l.mu.Lock()
	if l.failed != nil {
		err := l.failed
		l.mu.Unlock()
		return nil, err
	}
	l.pending[id] = outcome
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		delete(l.pending, id)
		l.mu.Unlock()
	}()

	l.writeMu.Lock()
	_, err := l.conn.Write(append(frame, '\n'))
	l.writeMu.Unlock()
	if err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-outcome:
		if result.err != nil {
			return nil, result.err
		}
		var response RPCResponse
		if err := DecodeJSON(result.frame, &response); err != nil {
			return nil, err
		}
		return &response, nil
	}
}

// deliver routes one response frame to its waiting request. It reports false
// when the id matches nothing: the stream is then not following the protocol.
func (l *liveSession) deliver(frame []byte) bool {
	var response RPCResponse
	if err := DecodeJSON(frame, &response); err != nil {
		return false
	}
	var id string
	if err := json.Unmarshal(response.ID, &id); err != nil {
		return false
	}
	l.mu.Lock()
	outcome := l.pending[id]
	l.mu.Unlock()
	if outcome == nil {
		return false
	}
	outcome <- rpcOutcome{frame: frame}
	return true
}

// fail wakes every waiting request with err and refuses new ones.
func (l *liveSession) fail(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failed == nil {
		l.failed = err
	}
	for id, outcome := range l.pending {
		delete(l.pending, id)
		outcome <- rpcOutcome{err: l.failed}
	}
}

// setLive records the accepted connection.
func (c *jobSubscriptionClient) setLive(live *liveSession) {
	c.liveMu.Lock()
	c.live = live
	c.liveMu.Unlock()
}

// clearLive forgets the connection only if it is still the current one.
func (c *jobSubscriptionClient) clearLive(live *liveSession) {
	c.liveMu.Lock()
	if c.live == live {
		c.live = nil
	}
	c.liveMu.Unlock()
}

// Answer sends the human answer to the checkpoint of the followed Job over the
// live subscription. The broker applies it with its own database handle:
// Studio never opens the workspace database. A repeated answer is accepted
// with AlreadyAnswered.
func (c *jobSubscriptionClient) Answer(ctx context.Context, answer string, selections []string) (AnswerAccepted, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	c.liveMu.Lock()
	live := c.live
	c.liveMu.Unlock()
	if live == nil {
		return AnswerAccepted{}, ErrNoLiveSession
	}
	requestID := "answer-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	params, err := json.Marshal(jobProtocolParams{
		Protocol: jobSubscriptionClientProtocol, Version: 1, Type: "answer",
		RequestID: requestID, JobID: c.JobID, Answer: answer, Selections: selections,
	})
	if err != nil {
		return AnswerAccepted{}, err
	}
	id, err := json.Marshal(requestID)
	if err != nil {
		return AnswerAccepted{}, err
	}
	frame, err := json.Marshal(jobRPCRequest{JSONRPC: "2.0", ID: id, Method: "jobs/answer", Params: params})
	if err != nil {
		return AnswerAccepted{}, err
	}
	response, err := live.send(ctx, requestID, frame)
	if err != nil {
		return AnswerAccepted{}, err
	}
	if response.Error != nil {
		return AnswerAccepted{}, &RPCFailure{Code: response.Error.Code, Message: response.Error.Message, Data: response.Error.Data}
	}
	payload, err := json.Marshal(response.Result)
	if err != nil {
		return AnswerAccepted{}, err
	}
	var accepted AnswerAccepted
	if err := json.Unmarshal(payload, &accepted); err != nil {
		return AnswerAccepted{}, err
	}
	if accepted.Type != "answer_accepted" || accepted.RequestID != requestID || accepted.JobID != c.JobID {
		return AnswerAccepted{}, fmt.Errorf("ipc: invalid answer acceptance")
	}
	return accepted, nil
}

// Answer sends the human answer to the checkpoint of the followed Job. The
// broker applies it; the caller only receives its acceptance.
func (s *Session) Answer(ctx context.Context, answer string) (AnswerAccepted, error) {
	return s.client.Answer(ctx, answer, nil)
}
