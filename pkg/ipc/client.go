package ipc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

const jobSubscriptionClientProtocol = "pandorx.job-subscription"

type jobSubscriptionCursorStore interface {
	Load() (int64, error)
	Save(int64) error
}

// Client follows one Job's event stream over IPC: it dials, resumes from the
// confirmed cursor, delivers each event and persists it. It never opens the
// workspace database.
type jobSubscriptionClient struct {
	// Dial opens one connection to the broker.
	Dial func(context.Context) (net.Conn, error)
	// JobID is the Job whose events are followed.
	JobID string
	// Store persists the confirmed cursor across reconnections.
	Store jobSubscriptionCursorStore
	// Consume receives each event in order; an error ends the session.
	Consume func(context.Context, project.DelegateJobEvent) error
	// Observe, when set, learns the lifecycle of each connection: Connected
	// once the broker accepts, Disconnected with the error that ended it
	// before a retry. A UI marks its data stale between the two.
	Observe Observer

	// live is the accepted connection outgoing requests are sent on; nil
	// while disconnected.
	liveMu sync.Mutex
	live   *liveSession
}

// Observer follows the lifecycle of a subscription.
type Observer interface {
	Connected()
	Disconnected(err error)
}

// Client is the exported name of the subscription client.
type Client = jobSubscriptionClient

type jobSubscriptionEventEnvelope struct {
	Protocol       string                   `json:"protocol"`
	Version        int                      `json:"version"`
	Type           string                   `json:"type"`
	SubscriptionID string                   `json:"subscription_id"`
	Event          project.DelegateJobEvent `json:"event"`
}

type jobSubscriptionPermanentError struct{ err error }

func (e *jobSubscriptionPermanentError) Error() string { return e.err.Error() }
func (e *jobSubscriptionPermanentError) Unwrap() error { return e.err }

func (c *jobSubscriptionClient) Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if c == nil || c.Dial == nil || c.Store == nil || c.JobID == "" {
		return fmt.Errorf("job subscription client requires a dialer, cursor store, and job id")
	}
	if c.Consume == nil {
		return fmt.Errorf("job subscription client requires an event consumer")
	}
	backoff := 100 * time.Millisecond
	for ctx.Err() == nil {
		cursor, err := c.Store.Load()
		if err != nil {
			return err
		}
		conn, err := c.Dial(ctx)
		if err == nil {
			retry, sessionErr := c.runSession(ctx, conn, cursor)
			_ = conn.Close()
			if ctx.Err() != nil {
				return nil
			}
			if !retry {
				if c.Observe != nil && sessionErr != nil {
					c.Observe.Disconnected(sessionErr)
				}
				return sessionErr
			}
			if c.Observe != nil {
				c.Observe.Disconnected(sessionErr)
			}
		} else if ctx.Err() != nil {
			return nil
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil
		case <-timer.C:
		}
		if backoff < 2*time.Second {
			backoff *= 2
		}
	}
	return nil
}

func (c *jobSubscriptionClient) runSession(ctx context.Context, conn net.Conn, cursor int64) (bool, error) {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	requestID := "client-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	params, _ := json.Marshal(jobProtocolParams{Protocol: jobSubscriptionClientProtocol, Version: 1, Type: "subscribe", RequestID: requestID, JobID: c.JobID, AfterCursor: json.RawMessage(strconv.FormatInt(cursor, 10))})
	id, _ := json.Marshal(requestID)
	frame, err := json.Marshal(jobRPCRequest{JSONRPC: "2.0", ID: id, Method: "jobs/subscribe", Params: params})
	if err != nil {
		return false, &jobSubscriptionPermanentError{err}
	}
	if err := writeJobSubscriptionFrame(conn, frame); err != nil {
		return true, err
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), jobStdioMaxFrame+1)
	response, _, isNotification, err := readJobSubscriptionMessage(scanner)
	if err != nil {
		if scanner.Err() != nil && !errors.Is(scanner.Err(), bufio.ErrTooLong) || errors.Is(err, io.EOF) {
			return true, err
		}
		if errors.Is(err, bufio.ErrTooLong) {
			return false, &jobSubscriptionPermanentError{err}
		}
		return false, &jobSubscriptionPermanentError{err}
	}
	if isNotification || response.JSONRPC != "2.0" || response.Error != nil {
		return false, &jobSubscriptionPermanentError{fmt.Errorf("invalid job subscription response")}
	}
	var responseID string
	if err := json.Unmarshal(response.ID, &responseID); err != nil || responseID != requestID {
		return false, &jobSubscriptionPermanentError{fmt.Errorf("job subscription response id mismatch")}
	}
	acceptedBytes, err := json.Marshal(response.Result)
	var accepted jobSubscriptionAccepted
	if err != nil || json.Unmarshal(acceptedBytes, &accepted) != nil || accepted.Protocol != jobSubscriptionClientProtocol || accepted.Version != 1 || accepted.Type != "accepted" || accepted.RequestID != requestID || accepted.JobID != c.JobID || accepted.AfterCursor != cursor || accepted.SubscriptionID == "" {
		return false, &jobSubscriptionPermanentError{fmt.Errorf("invalid job subscription acceptance")}
	}
	if c.Observe != nil {
		c.Observe.Connected()
	}
	live := newLiveSession(conn)
	c.setLive(live)
	defer c.clearLive(live)
	defer live.fail(io.EOF)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return false, nil
		}
		var header struct {
			Method string `json:"method"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &header); err != nil {
			return false, &jobSubscriptionPermanentError{fmt.Errorf("invalid job subscription frame: %w", err)}
		}
		if header.Method == "" {
			// A response to a request this client sent (an answer).
			if !live.deliver(scanner.Bytes()) {
				return false, &jobSubscriptionPermanentError{fmt.Errorf("unexpected job subscription response")}
			}
			continue
		}
		var message jobRPCNotification
		if err := decodeJobSubscriptionJSON(scanner.Bytes(), &message); err != nil || message.JSONRPC != "2.0" || message.Method != "jobs/event" {
			return false, &jobSubscriptionPermanentError{fmt.Errorf("invalid job event notification")}
		}
		paramsBytes, err := json.Marshal(message.Params)
		var envelope jobSubscriptionEventEnvelope
		if err != nil || json.Unmarshal(paramsBytes, &envelope) != nil || envelope.Protocol != jobSubscriptionClientProtocol || envelope.Version != 1 || envelope.Type != "job_event" || envelope.SubscriptionID != accepted.SubscriptionID || envelope.Event.JobID != c.JobID || envelope.Event.Cursor <= cursor {
			return false, &jobSubscriptionPermanentError{fmt.Errorf("invalid or out-of-order job event")}
		}
		if err := c.Consume(ctx, envelope.Event); err != nil {
			if ctx.Err() != nil {
				return false, nil
			}
			return false, &jobSubscriptionPermanentError{fmt.Errorf("deliver job event: %w", err)}
		}
		if err := c.Store.Save(envelope.Event.Cursor); err != nil {
			return false, &jobSubscriptionPermanentError{fmt.Errorf("persist delivered job cursor: %w", err)}
		}
		cursor = envelope.Event.Cursor
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return false, &jobSubscriptionPermanentError{err}
		}
		return true, err
	}
	return true, io.EOF
}

func readJobSubscriptionMessage(scanner *bufio.Scanner) (jobRPCResponse, jobRPCNotification, bool, error) {
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return jobRPCResponse{}, jobRPCNotification{}, false, err
		}
		return jobRPCResponse{}, jobRPCNotification{}, false, io.EOF
	}
	var header struct {
		Method string `json:"method"`
	}
	if err := json.Unmarshal(scanner.Bytes(), &header); err != nil {
		return jobRPCResponse{}, jobRPCNotification{}, false, err
	}
	if header.Method != "" {
		var message jobRPCNotification
		return jobRPCResponse{}, message, true, decodeJobSubscriptionJSON(scanner.Bytes(), &message)
	}
	var response jobRPCResponse
	return response, jobRPCNotification{}, false, decodeJobSubscriptionJSON(scanner.Bytes(), &response)
}

func decodeJobSubscriptionJSON(frame []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(frame))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple JSON values in job frame")
		}
		return err
	}
	return nil
}

func writeJobSubscriptionFrame(conn net.Conn, frame []byte) error {
	frame = append(frame, '\n')
	for len(frame) > 0 {
		written, err := conn.Write(frame)
		if err != nil {
			return err
		}
		if written == 0 {
			return io.ErrShortWrite
		}
		frame = frame[written:]
	}
	return nil
}

// EventEnvelope is the payload of one job event notification.
type EventEnvelope = jobSubscriptionEventEnvelope

// PermanentError ends the subscription when retrying cannot fix it.
type PermanentError = jobSubscriptionPermanentError

// NewPermanentError marks err as permanent.
func NewPermanentError(err error) *PermanentError { return &jobSubscriptionPermanentError{err} }

// ReadMessage reads one subscribe response or notification.
func ReadMessage(scanner *bufio.Scanner) (RPCResponse, RPCNotification, bool, error) {
	return readJobSubscriptionMessage(scanner)
}

// DecodeJSON decodes exactly one JSON value from a frame.
func DecodeJSON(frame []byte, target any) error { return decodeJobSubscriptionJSON(frame, target) }

// WriteFrame writes one newline-delimited frame.
func WriteFrame(conn net.Conn, frame []byte) error { return writeJobSubscriptionFrame(conn, frame) }

// CursorStore persists the confirmed cursor of a subscription so a
// reconnection resumes from it.
type CursorStore = jobSubscriptionCursorStore
