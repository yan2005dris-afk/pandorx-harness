package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	orchprocess "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/process"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

const (
	jobStdioMaxFrame       = 1 << 20
	jobStdioQueuedFrames   = 1
	jobStdioPollInterval   = 100 * time.Millisecond
	jobStdioEventPollLimit = 1000
)

type jobRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	IDText  string          `json:"-"`
}

type jobRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type jobRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *jobRPCError    `json:"error,omitempty"`
}

type jobRPCNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type jobProtocolParams struct {
	Protocol    string          `json:"protocol"`
	Version     int             `json:"version"`
	Type        string          `json:"type"`
	RequestID   string          `json:"request_id"`
	JobID       string          `json:"job_id"`
	AfterCursor json.RawMessage `json:"after_cursor"`
	Answer      string          `json:"answer"`
	Selections  []string        `json:"selections"`
}

type jobSubscriptionAccepted struct {
	Protocol       string `json:"protocol"`
	Version        int    `json:"version"`
	Type           string `json:"type"`
	RequestID      string `json:"request_id"`
	SubscriptionID string `json:"subscription_id"`
	JobID          string `json:"job_id"`
	AfterCursor    int64  `json:"after_cursor"`
}

type jobCheckpoint struct {
	Protocol    string                   `json:"protocol"`
	Version     int                      `json:"version"`
	Type        string                   `json:"type"`
	RequestID   string                   `json:"request_id"`
	JobID       string                   `json:"job_id"`
	State       string                   `json:"state"`
	Question    string                   `json:"question,omitempty"`
	Options     []sdomain.QuestionOption `json:"options,omitempty"`
	MultiSelect bool                     `json:"multi_select,omitempty"`
}

type jobSubscription struct {
	jobID          string
	subscriptionID string
	cursor         int64
}

type jobStdioSession struct {
	workspace     string
	dbPath        string
	writer        *jobStdioWriter
	diagnostics   io.Writer
	subscription  *jobSubscription
	closeDatabase func(close func() error) error
	ensureRunner  func(context.Context, string, string) error
	surface       project.AnswerSurface
}

type jobStdioWriter struct {
	mu  sync.Mutex
	out io.Writer
}

func newJobStdioCmd() *cobra.Command {
	var workspace string
	cmd := &cobra.Command{
		Use:   "stdio",
		Short: "Subscribe to durable Job events over local STDIO",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireParentOrchestrator("job stdio"); err != nil {
				return err
			}
			dir, err := resolveJobWorkspace(workspace)
			if err != nil {
				return err
			}
			dbPath, err := effectiveWorkerDBPath(dir)
			if err != nil {
				return err
			}
			return serveJobStdioWithDB(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr(), dir, dbPath, project.AnswerSurfaceStdio)
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	return cmd
}

func serveJobStdio(ctx context.Context, input io.Reader, output, diagnostics io.Writer, workspace string) error {
	dbPath, err := effectiveWorkerDBPath(workspace)
	if err != nil {
		return err
	}
	return serveJobStdioWithDB(ctx, input, output, diagnostics, workspace, dbPath, project.AnswerSurfaceStdio)
}

func serveJobStdioWithDB(ctx context.Context, input io.Reader, output, diagnostics io.Writer, workspace, dbPath string, surface project.AnswerSurface) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := fmt.Fprintln(diagnostics, "pandorx job stdio: protocol ready"); err != nil {
		return err
	}
	writer := &jobStdioWriter{out: output}
	session := &jobStdioSession{workspace: workspace, dbPath: dbPath, writer: writer, diagnostics: diagnostics, surface: surface}
	frames := make(chan stdioFrame, jobStdioQueuedFrames)
	go readStdioFrames(ctx, input, frames)
	ticker := time.NewTicker(jobStdioPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if closer, ok := input.(io.Closer); ok {
				_ = closer.Close()
			}
			return nil
		case frame, ok := <-frames:
			if !ok {
				return nil
			}
			if frame.err != nil {
				_ = writer.write(jobRPCResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: rpcError(-32700, "parse error", "parse_error")})
				_, _ = fmt.Fprintf(diagnostics, "pandorx job stdio: input frame rejected: %v\n", frame.err)
				return frame.err
			}
			if len(frame.data) > jobStdioMaxFrame {
				_ = writer.write(jobRPCResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: rpcError(-32700, "parse error", "parse_error")})
				return errors.New("protocol input frame exceeds size limit")
			}
			if err := session.dispatch(ctx, frame.data); err != nil {
				return err
			}
		case <-ticker.C:
			if session.subscription == nil {
				continue
			}
			events, err := listDurableJobEventsFromDB(ctx, session.dbPath, session.subscription.jobID, session.subscription.cursor, jobStdioEventPollLimit)
			if err != nil {
				_, _ = fmt.Fprintf(diagnostics, "pandorx job stdio: event polling failed: %v\n", err)
				return err
			}
			for _, event := range events {
				if err := writer.write(jobRPCNotification{JSONRPC: "2.0", Method: "jobs/event", Params: map[string]any{
					"protocol": "pandorx.job-subscription", "version": 1, "type": "job_event", "subscription_id": session.subscription.subscriptionID, "event": event,
				}}); err != nil {
					return err
				}
				session.subscription.cursor = event.Cursor
			}
		}
	}
}

type stdioFrame struct {
	data []byte
	err  error
}

func readStdioFrames(ctx context.Context, input io.Reader, frames chan<- stdioFrame) {
	defer close(frames)
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), jobStdioMaxFrame+1)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		select {
		case frames <- stdioFrame{data: line}:
		case <-ctx.Done():
			return
		}
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			err = errors.New("protocol input frame exceeds size limit")
		}
		select {
		case frames <- stdioFrame{err: err}:
		case <-ctx.Done():
		}
	}
}

func (s *jobStdioSession) dispatch(ctx context.Context, frame []byte) error {
	request, err := decodeJobRPCRequest(frame)
	if err != nil {
		return s.writer.write(jobRPCResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: err})
	}
	result, failure := s.handle(ctx, request)
	if failure != nil {
		if data, ok := failure.Data.(map[string]string); ok {
			failure.Data = map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "error", "request_id": request.IDText, "error": map[string]string{"code": data["code"]}}
		}
		return s.writer.write(jobRPCResponse{JSONRPC: "2.0", ID: request.ID, Error: failure})
	}
	return s.writer.write(jobRPCResponse{JSONRPC: "2.0", ID: request.ID, Result: result})
}

func decodeJobRPCRequest(frame []byte) (jobRPCRequest, *jobRPCError) {
	var request jobRPCRequest
	if err := json.Unmarshal(frame, &request); err != nil {
		return request, rpcError(-32700, "parse error", "parse_error")
	}
	if request.JSONRPC != "2.0" || request.Method == "" || len(request.ID) == 0 {
		return request, rpcError(-32600, "invalid request", "invalid_request")
	}
	if err := json.Unmarshal(request.ID, &request.IDText); err != nil || strings.TrimSpace(request.IDText) == "" {
		return request, rpcError(-32600, "invalid request", "invalid_request")
	}
	return request, nil
}

func (s *jobStdioSession) handle(ctx context.Context, request jobRPCRequest) (any, *jobRPCError) {
	var params jobProtocolParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	if params.Protocol != "pandorx.job-subscription" || params.Version != 1 {
		return nil, rpcError(-32602, "unsupported protocol version", "unsupported_version")
	}
	if params.RequestID != request.IDText || strings.TrimSpace(params.JobID) == "" {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	switch request.Method {
	case "jobs/subscribe":
		if params.Type != "subscribe" || len(params.AfterCursor) == 0 || string(params.AfterCursor) == "null" {
			return nil, rpcError(-32602, "invalid params", "invalid_params")
		}
		var afterCursor int64
		if err := json.Unmarshal(params.AfterCursor, &afterCursor); err != nil || afterCursor < 0 {
			return nil, rpcError(-32602, "invalid cursor", "invalid_cursor")
		}
		if s.subscription != nil {
			return nil, rpcError(-32602, "subscription already open", "subscription_exists")
		}
		if _, err := getJobReadOnly(ctx, s.dbPath, params.JobID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, rpcError(-32004, "job not found", "job_not_found")
			}
			_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: subscribe failed for job %s: %v\n", params.JobID, err)
			return nil, rpcError(-32000, "job unavailable", "internal_error")
		}
		subscriptionID := "sub-" + params.RequestID
		s.subscription = &jobSubscription{jobID: params.JobID, subscriptionID: subscriptionID, cursor: afterCursor}
		return jobSubscriptionAccepted{Protocol: params.Protocol, Version: 1, Type: "accepted", RequestID: params.RequestID, SubscriptionID: subscriptionID, JobID: params.JobID, AfterCursor: afterCursor}, nil
	case "jobs/checkpoint", "jobs/answer", "jobs/close":
		if s.subscription == nil || params.JobID != s.subscription.jobID {
			return nil, rpcError(-32602, "no matching subscription", "subscription_not_found")
		}
		expected := map[string]string{"jobs/checkpoint": "checkpoint", "jobs/answer": "answer", "jobs/close": "close"}[request.Method]
		if params.Type != expected {
			return nil, rpcError(-32602, "invalid params", "invalid_params")
		}
		switch request.Method {
		case "jobs/checkpoint":
			job, err := getJobReadOnly(ctx, s.dbPath, params.JobID)
			if err != nil {
				return nil, rpcError(-32000, "job unavailable", "internal_error")
			}
			checkpoint := jobCheckpoint{Protocol: params.Protocol, Version: 1, Type: "checkpoint", RequestID: params.RequestID, JobID: job.ID, State: job.State}
			if job.State == string(project.DelegateJobNeedsInput) && !strings.HasPrefix(job.Question, project.ChildDelegationPrefix) {
				checkpoint.Question, checkpoint.Options, checkpoint.MultiSelect = job.Question, job.Options, job.MultiSelect
			}
			return checkpoint, nil
		case "jobs/answer":
			db, err := platsqlite.Open(s.dbPath, platsqlite.ScopeWorkspace)
			if err != nil {
				return nil, rpcError(-32000, "job unavailable", "internal_error")
			}
			repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
			err = resumeJobInputCheckpoint(ctx, repo, params.JobID, params.Answer, params.Selections, params.RequestID, s.surface)
			alreadyAnswered := errors.Is(err, delegate_jobs.ErrAlreadyAnswered)
			if alreadyAnswered {
				err = nil
			}
			closeDatabase := db.Close
			if s.closeDatabase != nil {
				closeDatabase = func() error { return s.closeDatabase(db.Close) }
			}
			closeErr := closeDatabase()
			if err != nil {
				if errors.Is(err, errJobAnswerNotRespondable) {
					return nil, rpcError(-32001, "job is not respondable", "not_respondable")
				}
				if errors.Is(err, errJobAnswerInvalid) {
					return nil, rpcError(-32602, "invalid answer", "invalid_answer")
				}
				_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: answer failed for job %s: %v\n", params.JobID, err)
				return nil, rpcError(-32000, "job unavailable", "internal_error")
			}
			if closeErr != nil {
				_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: database close failed after answer was applied for job %s: %v\n", params.JobID, closeErr)
			}
			ensureRunner := s.ensureRunner
			if ensureRunner == nil {
				ensureRunner = func(ctx context.Context, workspace, dbPath string) error {
					_, err := orchprocess.NewWorkerSpawnerExec(workspace, dbPath).EnsureRunner(ctx, 1)
					return err
				}
			}
			accepted := map[string]any{"protocol": params.Protocol, "version": 1, "type": "answer_accepted", "request_id": params.RequestID, "job_id": params.JobID}
			if alreadyAnswered {
				accepted["already_answered"] = true
			}
			if err := ensureRunner(ctx, s.workspace, s.dbPath); err != nil {
				_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: runner start failed for job %s; answer accepted and job remains queued for a runner: %v\n", params.JobID, err)
				accepted["job_state"], accepted["runner_status"] = "queued", "unavailable"
			}
			return accepted, nil
		default:
			s.subscription = nil
			return map[string]any{"protocol": params.Protocol, "version": 1, "type": "closed", "request_id": params.RequestID, "job_id": params.JobID}, nil
		}
	default:
		return nil, rpcError(-32601, "method not found", "method_not_found")
	}
}

func getJobReadOnly(ctx context.Context, dbPath, jobID string) (*project.DelegateJob, error) {
	db, err := platsqlite.OpenReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return projectsqlite.NewDelegateJobRepositorySQLite(db.DB).Get(ctx, jobID)
}

func rpcError(code int, message, appCode string) *jobRPCError {
	return &jobRPCError{Code: code, Message: message, Data: map[string]string{"code": appCode}}
}

func (w *jobStdioWriter) write(message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if len(data) > jobStdioMaxFrame {
		return errors.New("protocol frame exceeds size limit")
	}
	data = append(data, '\n')
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.out.Write(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	return nil
}
