package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestJobStdioProcessHelper(t *testing.T) {
	if os.Getenv("PANDORX_JOB_STDIO_HELPER") != "1" {
		return
	}
	root := newRootCmd()
	root.SetArgs([]string{"job", "stdio", "--workspace", os.Getenv("PANDORX_WORKSPACE")})
	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestJobStdioProcessStreamsDurableEventsAndDisconnectDoesNotMutateJob(t *testing.T) {
	workspace := t.TempDir()
	dbPath := workerDBPath(workspace)
	t.Setenv("PANDORX_DB", dbPath)
	seedNeedsInputJob(t, dbPath, "stdio-subscription", "Synthetic current question")

	process := startJobStdioProcess(t, workspace, dbPath)
	defer process.stop(t)
	process.send(t, map[string]any{
		"jsonrpc": "2.0", "id": "sub-1", "method": "jobs/subscribe",
		"params": map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "subscribe", "request_id": "sub-1", "job_id": "stdio-subscription", "after_cursor": 0},
	})
	accepted := process.response(t, "sub-1")
	result := accepted["result"].(map[string]any)
	if result["type"] != "accepted" || result["job_id"] != "stdio-subscription" || result["after_cursor"] != float64(0) {
		t.Fatalf("subscribe result = %#v", result)
	}
	firstEvent := process.event(t, func(map[string]any) bool { return true })
	secondEvent := process.event(t, func(map[string]any) bool { return true })
	checkpointEvent := process.event(t, func(map[string]any) bool { return true })
	if firstEvent["cursor"].(float64) >= secondEvent["cursor"].(float64) || secondEvent["cursor"].(float64) >= checkpointEvent["cursor"].(float64) {
		t.Fatalf("events were not delivered in cursor order: %v, %v, %v", firstEvent["cursor"], secondEvent["cursor"], checkpointEvent["cursor"])
	}
	if checkpointEvent["state"] != "needs_input" {
		t.Fatalf("latest seeded event state = %v, want needs_input", checkpointEvent["state"])
	}
	if checkpointEvent["cursor"].(float64) <= 0 {
		t.Fatalf("checkpoint event cursor = %#v", checkpointEvent["cursor"])
	}
	if strings.Contains(string(mustJSON(t, checkpointEvent)), "Synthetic current question") || strings.Contains(string(mustJSON(t, checkpointEvent)), "synthetic private task") {
		t.Fatal("durable event leaked private task or current checkpoint question")
	}
	process.send(t, map[string]any{
		"jsonrpc": "2.0", "id": "close-1", "method": "jobs/close",
		"params": map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "close", "request_id": "close-1", "job_id": "stdio-subscription"},
	})
	closed := process.response(t, "close-1")["result"].(map[string]any)
	if closed["type"] != "closed" || closed["request_id"] != "close-1" {
		t.Fatal("close response missing")
	}
	process.send(t, map[string]any{
		"jsonrpc": "2.0", "id": "sub-2", "method": "jobs/subscribe",
		"params": map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "subscribe", "request_id": "sub-2", "job_id": "stdio-subscription", "after_cursor": firstEvent["cursor"]},
	})
	if process.response(t, "sub-2")["result"] == nil {
		t.Fatal("resubscribe response missing")
	}
	resumedFirst := process.event(t, func(map[string]any) bool { return true })
	resumedSecond := process.event(t, func(map[string]any) bool { return true })
	if resumedFirst["cursor"] != secondEvent["cursor"] || resumedSecond["cursor"] != checkpointEvent["cursor"] {
		t.Fatalf("exclusive resume returned cursors %v, %v; want %v, %v", resumedFirst["cursor"], resumedSecond["cursor"], secondEvent["cursor"], checkpointEvent["cursor"])
	}
	process.closeInput(t)
	process.wait(t)
	if !strings.Contains(process.stderr.String(), "protocol ready") {
		t.Fatalf("stderr missing diagnostics: %q", process.stderr.String())
	}
	stored := getJob(t, dbPath, "stdio-subscription")
	if stored.State != "needs_input" {
		t.Fatalf("job after close/EOF = %q, want needs_input", stored.State)
	}
}

func TestJobStdioProcessAnswersNeedsInputAndPublishesDurableTransition(t *testing.T) {
	workspace := t.TempDir()
	dbPath := workerDBPath(workspace)
	t.Setenv("PANDORX_DB", dbPath)
	seedNeedsInputJob(t, dbPath, "stdio-answer", "Choose a mode")
	process := startJobStdioProcess(t, workspace, dbPath)
	defer process.stop(t)
	process.send(t, map[string]any{
		"jsonrpc": "2.0", "id": "sub-answer", "method": "jobs/subscribe",
		"params": map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "subscribe", "request_id": "sub-answer", "job_id": "stdio-answer", "after_cursor": 0},
	})
	process.response(t, "sub-answer")
	checkpointEvent := process.event(t, func(event map[string]any) bool { return event["state"] == "needs_input" })
	process.send(t, map[string]any{
		"jsonrpc": "2.0", "id": "checkpoint-1", "method": "jobs/checkpoint",
		"params": map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "checkpoint", "request_id": "checkpoint-1", "job_id": "stdio-answer"},
	})
	checkpoint := process.response(t, "checkpoint-1")["result"].(map[string]any)
	if checkpoint["type"] != "checkpoint" || checkpoint["state"] != "needs_input" || checkpoint["question"] != "Choose a mode" {
		t.Fatalf("checkpoint response = %#v", checkpoint)
	}
	process.send(t, map[string]any{
		"jsonrpc": "2.0", "id": "answer-1", "method": "jobs/answer",
		"params": map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "answer", "request_id": "answer-1", "job_id": "stdio-answer", "answer": "continue"},
	})
	answer := process.response(t, "answer-1")["result"].(map[string]any)
	if answer["type"] != "answer_accepted" || answer["request_id"] != "answer-1" {
		t.Fatalf("answer response = %#v", answer)
	}
	resumedEvent := process.event(t, func(event map[string]any) bool {
		return event["from_state"] == "needs_input" && event["state"] == "queued"
	})
	if resumedEvent["cursor"].(float64) <= checkpointEvent["cursor"].(float64) {
		t.Fatalf("resume event cursor %v did not follow checkpoint %v", resumedEvent["cursor"], checkpointEvent["cursor"])
	}
	events, err := listDurableJobEvents(context.Background(), workspace, "stdio-answer", int64(checkpointEvent["cursor"].(float64)), 100)
	if err != nil || len(events) != 1 || events[0].Cursor != int64(resumedEvent["cursor"].(float64)) {
		t.Fatalf("durable answer transitions = %+v, error = %v", events, err)
	}
	process.send(t, map[string]any{
		"jsonrpc": "2.0", "id": "checkpoint-2", "method": "jobs/checkpoint",
		"params": map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "checkpoint", "request_id": "checkpoint-2", "job_id": "stdio-answer"},
	})
	current := process.response(t, "checkpoint-2")["result"].(map[string]any)
	if current["state"] != "queued" || current["question"] != nil || current["options"] != nil {
		t.Fatalf("checkpoint after answer = %#v", current)
	}
	process.send(t, map[string]any{
		"jsonrpc": "2.0", "id": "answer-2", "method": "jobs/answer",
		"params": map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "answer", "request_id": "answer-2", "job_id": "stdio-answer", "answer": "duplicate"},
	})
	if process.response(t, "answer-2")["error"] == nil {
		t.Fatal("answer outside needs_input was not rejected")
	}
	stored := getJob(t, dbPath, "stdio-answer")
	if stored.State != "queued" || stored.UserAnswer != "continue" {
		t.Fatalf("answered job = state %q answer %q", stored.State, stored.UserAnswer)
	}
	process.closeInput(t)
	process.wait(t)
}

func TestJobStdioAnswerAcknowledgesCommittedResumeWhenPostMutationStepsFail(t *testing.T) {
	workspace := t.TempDir()
	dbPath := workerDBPath(workspace)
	t.Setenv("PANDORX_DB", dbPath)
	seedNeedsInputJob(t, dbPath, "stdio-answer-failure", "Choose a mode")

	closeErr := errors.New("simulated database close failure")
	runnerErr := errors.New("simulated runner start failure")
	var diagnostics bytes.Buffer
	runnerCalled := false
	session := &jobStdioSession{
		workspace:    workspace,
		diagnostics:  &diagnostics,
		subscription: &jobSubscription{jobID: "stdio-answer-failure"},
		closeDatabase: func(close func() error) error {
			if err := close(); err != nil {
				return err
			}
			return closeErr
		},
		ensureRunner: func(context.Context, string, string) error {
			runnerCalled = true
			return runnerErr
		},
	}
	request := jobRPCRequest{
		JSONRPC: "2.0",
		IDText:  "answer-failure-1",
		Method:  "jobs/answer",
		Params: mustJSON(t, map[string]any{
			"protocol": "pandorx.job-subscription", "version": 1, "type": "answer",
			"request_id": "answer-failure-1", "job_id": "stdio-answer-failure", "answer": "continue",
		}),
	}
	result, rpcErr := session.handle(context.Background(), request)
	if rpcErr != nil {
		t.Errorf("answer RPC error = %#v, want successful acknowledgement", rpcErr)
	}
	if resultMap, ok := result.(map[string]any); !ok {
		t.Errorf("answer result = %#v, want answer_accepted result", result)
	} else if resultMap["type"] != "answer_accepted" || resultMap["job_state"] != "queued" || resultMap["runner_status"] != "unavailable" {
		t.Errorf("answer result = %#v, want accepted queued job with unavailable runner", resultMap)
	}
	if !runnerCalled {
		t.Error("runner was not attempted after database close error")
	}
	if !strings.Contains(diagnostics.String(), closeErr.Error()) || !strings.Contains(diagnostics.String(), runnerErr.Error()) {
		t.Errorf("diagnostics = %q, want both post-mutation errors", diagnostics.String())
	}
	stored := getJob(t, dbPath, "stdio-answer-failure")
	if stored.State != "queued" || stored.UserAnswer != "continue" {
		t.Errorf("stored job after RPC = state %q answer %q, want queued/continue", stored.State, stored.UserAnswer)
	}
}

func TestJobStdioRejectsInvalidRequestsAndOversizedFrames(t *testing.T) {
	for _, test := range []struct {
		name   string
		params map[string]any
		code   string
	}{
		{name: "version", params: map[string]any{"protocol": "pandorx.job-subscription", "version": 2, "type": "subscribe", "request_id": "version", "job_id": "job", "after_cursor": 0}, code: "unsupported_version"},
		{name: "negative cursor", params: map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "subscribe", "request_id": "cursor", "job_id": "job", "after_cursor": -1}, code: "invalid_cursor"},
		{name: "fractional cursor", params: map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "subscribe", "request_id": "cursor", "job_id": "job", "after_cursor": 1.5}, code: "invalid_cursor"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			session := &jobStdioSession{writer: &jobStdioWriter{out: &output}}
			request := map[string]any{"jsonrpc": "2.0", "id": test.params["request_id"], "method": "jobs/subscribe", "params": test.params}
			frame, err := json.Marshal(request)
			if err != nil {
				t.Fatal(err)
			}
			if err := session.dispatch(context.Background(), frame); err != nil {
				t.Fatal(err)
			}
			var response jobRPCResponse
			if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
				t.Fatal(err)
			}
			if response.Error == nil {
				t.Fatal("expected RPC error response")
			}
			data, ok := response.Error.Data.(map[string]any)
			appError, appErrorOK := data["error"].(map[string]any)
			if !ok || !appErrorOK || appError["code"] != test.code {
				t.Fatalf("error response = %#v, want %q", response.Error, test.code)
			}
		})
	}

	var output, diagnostics bytes.Buffer
	frame := strings.Repeat("x", jobStdioMaxFrame+1) + "\n"
	err := serveJobStdio(context.Background(), strings.NewReader(frame), &output, &diagnostics, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("oversized frame error = %v", err)
	}
	var response jobRPCResponse
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil || response.Error == nil || response.Error.Code != -32700 {
		t.Fatalf("oversized frame response = %#v, decode error = %v", response, err)
	}
}

func TestJobStdioWriterSerializesConcurrentFrames(t *testing.T) {
	var output bytes.Buffer
	writer := &jobStdioWriter{out: &output}
	const count = 64
	var wait sync.WaitGroup
	for i := 0; i < count; i++ {
		wait.Add(1)
		go func(id int) {
			defer wait.Done()
			if err := writer.write(jobRPCResponse{JSONRPC: "2.0", ID: json.RawMessage(fmt.Sprintf("%d", id)), Result: id}); err != nil {
				t.Errorf("write response: %v", err)
			}
		}(i)
	}
	wait.Wait()
	scanner := bufio.NewScanner(bytes.NewReader(output.Bytes()))
	seen := make(map[int]bool, count)
	for scanner.Scan() {
		var response jobRPCResponse
		if err := json.Unmarshal(scanner.Bytes(), &response); err != nil {
			t.Fatalf("invalid output frame %q: %v", scanner.Text(), err)
		}
		var id int
		if err := json.Unmarshal(response.ID, &id); err != nil {
			t.Fatal(err)
		}
		seen[id] = true
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(seen) != count {
		t.Fatalf("received %d serialized frames, want %d", len(seen), count)
	}
}

func TestDecodeJobRPCRequestRejectsMalformedAndUncorrelatedRequests(t *testing.T) {
	for _, frame := range []string{"{", `{"jsonrpc":"1.0","id":"bad-version","method":"jobs/subscribe"}`, `{"jsonrpc":"2.0","id":"","method":"jobs/subscribe"}`} {
		if _, rpcErr := decodeJobRPCRequest([]byte(frame)); rpcErr == nil {
			t.Errorf("decodeJobRPCRequest(%q) succeeded", frame)
		}
	}
}

func TestJobStdioWriterReturnsPipeError(t *testing.T) {
	err := (&jobStdioWriter{out: failingJobStdioWriter{}}).write(map[string]any{"jsonrpc": "2.0"})
	if !errors.Is(err, errJobStdioPipeClosed) {
		t.Fatalf("writer error = %v, want %v", err, errJobStdioPipeClosed)
	}
}

func TestJobStdioContextCancellationClosesInput(t *testing.T) {
	reader, input := io.Pipe()
	defer input.Close()
	workspace := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- serveJobStdio(ctx, reader, io.Discard, io.Discard, workspace)
	}()
	cancel()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("serveJobStdio after cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("serveJobStdio did not stop after context cancellation")
	}
}

func TestJobAnswerRejectsTextAndSelectionsTogether(t *testing.T) {
	if err := resumeJobInputCheckpoint(context.Background(), nil, "job", "answer", []string{"choice"}); !errors.Is(err, errJobAnswerInvalid) {
		t.Fatalf("answer with selections error = %v, want invalid-answer error", err)
	}
}

type failingJobStdioWriter struct{}

var errJobStdioPipeClosed = errors.New("test pipe closed")

func (failingJobStdioWriter) Write([]byte) (int, error) {
	return 0, errJobStdioPipeClosed
}

type jobStdioProcess struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	input  io.WriteCloser
	stdout *bufio.Scanner
	stderr bytes.Buffer
	done   chan error
}

func startJobStdioProcess(t *testing.T, workspace, dbPath string) *jobStdioProcess {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestJobStdioProcessHelper$")
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, run_flow.DelegatedRoleEnv+"=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "PANDORX_JOB_STDIO_HELPER=1", "PANDORX_WORKSPACE="+workspace, "PANDORX_DB="+dbPath, "PANDORX_NO_AUTOSTART=1")
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	process := &jobStdioProcess{cmd: cmd, cancel: cancel, input: input, stdout: bufio.NewScanner(stdout), done: make(chan error, 1)}
	cmd.Stderr = &process.stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	process.stdout.Buffer(make([]byte, 4096), 2<<20)
	go func() { process.done <- cmd.Wait() }()
	t.Cleanup(func() { process.stop(t) })
	return process
}

func (p *jobStdioProcess) send(t *testing.T, message any) {
	t.Helper()
	if err := json.NewEncoder(p.input).Encode(message); err != nil {
		t.Fatal(err)
	}
}

func (p *jobStdioProcess) next(t *testing.T) map[string]any {
	t.Helper()
	if !p.stdout.Scan() {
		t.Fatalf("STDIO closed: %v; stderr: %s", p.stdout.Err(), p.stderr.String())
	}
	var message map[string]any
	if err := json.Unmarshal(p.stdout.Bytes(), &message); err != nil || message["jsonrpc"] != "2.0" {
		t.Fatalf("invalid JSON-RPC stdout %q: %v", p.stdout.Text(), err)
	}
	return message
}

func (p *jobStdioProcess) response(t *testing.T, id string) map[string]any {
	t.Helper()
	for {
		message := p.next(t)
		if message["id"] == id {
			return message
		}
	}
}

func (p *jobStdioProcess) event(t *testing.T, match func(map[string]any) bool) map[string]any {
	t.Helper()
	for {
		message := p.next(t)
		if message["method"] != "jobs/event" {
			continue
		}
		params := message["params"].(map[string]any)
		if params["type"] != "job_event" || params["protocol"] != "pandorx.job-subscription" || params["version"] != float64(1) {
			t.Fatalf("invalid event envelope: %#v", params)
		}
		event := params["event"].(map[string]any)
		if match(event) {
			return event
		}
	}
}

func (p *jobStdioProcess) closeInput(t *testing.T) {
	t.Helper()
	if err := p.input.Close(); err != nil && err != os.ErrClosed {
		t.Fatal(err)
	}
}

func (p *jobStdioProcess) wait(t *testing.T) {
	t.Helper()
	select {
	case err := <-p.done:
		if err != nil {
			t.Fatalf("STDIO process exited: %v; stderr: %s", err, p.stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("STDIO process did not stop after EOF")
	}
}

func (p *jobStdioProcess) stop(t *testing.T) {
	t.Helper()
	p.cancel()
	_ = p.input.Close()
	if p.cmd.Process != nil && p.cmd.ProcessState == nil {
		_ = p.cmd.Process.Kill()
		select {
		case <-p.done:
		case <-time.After(time.Second):
			t.Error("could not stop STDIO test process")
		}
	}
}

func seedNeedsInputJob(t *testing.T, dbPath, id, question string) {
	t.Helper()
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	if err := repo.Enqueue(ctx, &project.DelegateJob{ID: id, Role: "implementer", Task: "synthetic private task", State: "queued"}); err != nil {
		db.Close()
		t.Fatal(err)
	}
	claimed, err := repo.Claim(ctx, "stdio-test-worker", time.Minute)
	if err != nil || claimed == nil || claimed.ID != id {
		db.Close()
		t.Fatalf("claim %s = %+v, %v", id, claimed, err)
	}
	if err := repo.PauseNeedsInput(ctx, leaseOf(claimed), question, "synthetic-lineage", "synthetic-step"); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func getJob(t *testing.T, dbPath, id string) *project.DelegateJob {
	t.Helper()
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	job, err := projectsqlite.NewDelegateJobRepositorySQLite(db.DB).Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
