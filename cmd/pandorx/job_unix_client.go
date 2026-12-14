//go:build linux || darwin

package main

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
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

const jobUnixClientProtocol = "pandorx.job-subscription"

type jobUnixClient struct {
	socketPath string
	jobID      string
	store      *jobCursorStore
	consume    func(context.Context, project.DelegateJobEvent) error
}

type jobUnixEventEnvelope struct {
	Protocol       string                   `json:"protocol"`
	Version        int                      `json:"version"`
	Type           string                   `json:"type"`
	SubscriptionID string                   `json:"subscription_id"`
	Event          project.DelegateJobEvent `json:"event"`
}

type jobUnixPermanentError struct{ err error }

func (e *jobUnixPermanentError) Error() string { return e.err.Error() }
func (e *jobUnixPermanentError) Unwrap() error { return e.err }

func newJobUnixClient(socketPath, workspace, dbPath, jobID string, consume func(context.Context, project.DelegateJobEvent) error) (*jobUnixClient, error) {
	if socketPath == "" || jobID == "" {
		return nil, fmt.Errorf("job unix client requires socket and job id")
	}
	store, err := newJobCursorStore(workspace, dbPath, jobID, jobUnixClientProtocol+"/1", "job_id")
	if err != nil {
		return nil, err
	}
	return &jobUnixClient{socketPath: socketPath, jobID: jobID, store: store, consume: consume}, nil
}

func (c *jobUnixClient) Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if c.consume == nil {
		return fmt.Errorf("job unix client requires an event consumer")
	}
	backoff := 100 * time.Millisecond
	for ctx.Err() == nil {
		cursor, err := c.store.load()
		if err != nil {
			return err
		}
		conn, err := (&net.Dialer{}).DialContext(ctx, "unix", c.socketPath)
		if err == nil {
			retry, sessionErr := c.runSession(ctx, conn, cursor)
			_ = conn.Close()
			if ctx.Err() != nil {
				return nil
			}
			if !retry {
				return sessionErr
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

func (c *jobUnixClient) runSession(ctx context.Context, conn net.Conn, cursor int64) (bool, error) {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	requestID := "client-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	params, _ := json.Marshal(jobProtocolParams{Protocol: jobUnixClientProtocol, Version: 1, Type: "subscribe", RequestID: requestID, JobID: c.jobID, AfterCursor: json.RawMessage(strconv.FormatInt(cursor, 10))})
	id, _ := json.Marshal(requestID)
	frame, err := json.Marshal(jobRPCRequest{JSONRPC: "2.0", ID: id, Method: "jobs/subscribe", Params: params})
	if err != nil {
		return false, &jobUnixPermanentError{err}
	}
	if err := writeJobUnixFrame(conn, frame); err != nil {
		return true, err
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), jobStdioMaxFrame+1)
	response, _, isNotification, err := readJobUnixMessage(scanner)
	if err != nil {
		if scanner.Err() != nil && !errors.Is(scanner.Err(), bufio.ErrTooLong) || errors.Is(err, io.EOF) {
			return true, err
		}
		if errors.Is(err, bufio.ErrTooLong) {
			return false, &jobUnixPermanentError{err}
		}
		return false, &jobUnixPermanentError{err}
	}
	if isNotification || response.JSONRPC != "2.0" || response.Error != nil {
		return false, &jobUnixPermanentError{fmt.Errorf("invalid job subscription response")}
	}
	var responseID string
	if err := json.Unmarshal(response.ID, &responseID); err != nil || responseID != requestID {
		return false, &jobUnixPermanentError{fmt.Errorf("job subscription response id mismatch")}
	}
	acceptedBytes, err := json.Marshal(response.Result)
	var accepted jobSubscriptionAccepted
	if err != nil || json.Unmarshal(acceptedBytes, &accepted) != nil || accepted.Protocol != jobUnixClientProtocol || accepted.Version != 1 || accepted.Type != "accepted" || accepted.RequestID != requestID || accepted.JobID != c.jobID || accepted.AfterCursor != cursor || accepted.SubscriptionID == "" {
		return false, &jobUnixPermanentError{fmt.Errorf("invalid job subscription acceptance")}
	}
	for scanner.Scan() {
		if ctx.Err() != nil {
			return false, nil
		}
		var message jobRPCNotification
		if err := decodeJobUnixJSON(scanner.Bytes(), &message); err != nil || message.JSONRPC != "2.0" || message.Method != "jobs/event" {
			return false, &jobUnixPermanentError{fmt.Errorf("invalid job event notification")}
		}
		paramsBytes, err := json.Marshal(message.Params)
		var envelope jobUnixEventEnvelope
		if err != nil || json.Unmarshal(paramsBytes, &envelope) != nil || envelope.Protocol != jobUnixClientProtocol || envelope.Version != 1 || envelope.Type != "job_event" || envelope.SubscriptionID != accepted.SubscriptionID || envelope.Event.JobID != c.jobID || envelope.Event.Cursor <= cursor {
			return false, &jobUnixPermanentError{fmt.Errorf("invalid or out-of-order job event")}
		}
		if err := c.consume(ctx, envelope.Event); err != nil {
			if ctx.Err() != nil {
				return false, nil
			}
			return false, &jobUnixPermanentError{fmt.Errorf("deliver job event: %w", err)}
		}
		if err := c.store.save(envelope.Event.Cursor); err != nil {
			return false, &jobUnixPermanentError{fmt.Errorf("persist delivered job cursor: %w", err)}
		}
		cursor = envelope.Event.Cursor
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return false, &jobUnixPermanentError{err}
		}
		return true, err
	}
	return true, io.EOF
}

func readJobUnixMessage(scanner *bufio.Scanner) (jobRPCResponse, jobRPCNotification, bool, error) {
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
		return jobRPCResponse{}, message, true, decodeJobUnixJSON(scanner.Bytes(), &message)
	}
	var response jobRPCResponse
	return response, jobRPCNotification{}, false, decodeJobUnixJSON(scanner.Bytes(), &response)
}

func decodeJobUnixJSON(frame []byte, target any) error {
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

func writeJobUnixFrame(conn net.Conn, frame []byte) error {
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
