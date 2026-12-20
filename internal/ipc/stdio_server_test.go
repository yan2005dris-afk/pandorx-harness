package ipc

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
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

func TestJobStdioProcessHelper(t *testing.T) {
	if os.Getenv("PANDORX_JOB_STDIO_HELPER") != "1" {
		return
	}
	workspace := os.Getenv("PANDORX_WORKSPACE")
	dbPath, err := EffectiveWorkerDBPath(workspace)
	if err != nil {
		os.Exit(1)
	}
	if err := ServeStdioWithDB(context.Background(), os.Stdin, os.Stdout, os.Stderr, workspace, dbPath, project.AnswerSurfaceStdio); err != nil {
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
	result, ok := accepted["result"].(map[string]any)
	if !ok {
		t.Fatalf("subscribe response missing result: response=%s; stderr=%q", mustJSON(t, accepted), process.stderr.String())
	}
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

func TestEffectiveWorkerDBPathRejectsInvalidWorkspace(t *testing.T) {
	t.Setenv("PANDORX_DB", "")
	if _, err := effectiveWorkerDBPath("invalid\x00workspace"); err == nil {
		t.Fatal("effectiveWorkerDBPath accepted an invalid workspace")
	}
}

func TestJobStdioPinsDatabaseOverrideForSession(t *testing.T) {
	workspace := t.TempDir()
	initialDB := filepath.Join(workspace, "initial.db")
	redirectedDB := filepath.Join(workspace, "redirected.db")
	seedNeedsInputJob(t, initialDB, "stdio-pinned-db", "Initial database question")
	seedNeedsInputJob(t, redirectedDB, "stdio-pinned-db", "Redirected database question")
	t.Setenv("PANDORX_DB", initialDB)

	var requests bytes.Buffer
	encoder := json.NewEncoder(&requests)
	for _, request := range []map[string]any{
		{"jsonrpc": "2.0", "id": "sub", "method": "jobs/subscribe", "params": map[string]any{
			"protocol": "pandorx.job-subscription", "version": 1, "type": "subscribe", "request_id": "sub", "job_id": "stdio-pinned-db", "after_cursor": 0,
		}},
		{"jsonrpc": "2.0", "id": "checkpoint", "method": "jobs/checkpoint", "params": map[string]any{
			"protocol": "pandorx.job-subscription", "version": 1, "type": "checkpoint", "request_id": "checkpoint", "job_id": "stdio-pinned-db",
		}},
		{"jsonrpc": "2.0", "id": "close", "method": "jobs/close", "params": map[string]any{
			"protocol": "pandorx.job-subscription", "version": 1, "type": "close", "request_id": "close", "job_id": "stdio-pinned-db",
		}},
	} {
		if err := encoder.Encode(request); err != nil {
			t.Fatal(err)
		}
	}

	var output bytes.Buffer
	var stderr bytes.Buffer
	input := &envChangingReader{reader: bytes.NewReader(requests.Bytes()), name: "PANDORX_DB", value: redirectedDB}
	if err := serveJobStdio(context.Background(), input, &output, &stderr, workspace); err != nil {
		t.Fatalf("serveJobStdio: %v", err)
	}
	var checkpoint map[string]any
	var checkpointResponse []byte
	scanner := bufio.NewScanner(&output)
	for scanner.Scan() {
		var message map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &message); err != nil {
			t.Fatal(err)
		}
		if message["id"] == "sub" {
			result, ok := message["result"].(map[string]any)
			if !ok {
				t.Fatalf("subscribe response missing result: response=%s; stderr=%q", scanner.Bytes(), stderr.String())
			}
			if result["type"] != "accepted" {
				t.Fatalf("subscribe response = %s; stderr=%q", scanner.Bytes(), stderr.String())
			}
		}
		if message["id"] == "checkpoint" {
			checkpointResponse = append(checkpointResponse[:0], scanner.Bytes()...)
			var ok bool
			checkpoint, ok = message["result"].(map[string]any)
			if !ok {
				t.Fatalf("checkpoint response missing result: response=%s; stderr=%q", checkpointResponse, stderr.String())
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if checkpoint == nil || checkpoint["question"] != "Initial database question" {
		t.Fatalf("checkpoint after PANDORX_DB changed = %#v, want initial database question; response=%s; stderr=%q", checkpoint, checkpointResponse, stderr.String())
	}
}

func TestJobStdioSessionKeepsDatabaseForAnswerPollAndRunner(t *testing.T) {
	workspace := t.TempDir()
	initialDB := filepath.Join(workspace, "initial.db")
	redirectedDB := filepath.Join(workspace, "redirected.db")
	seedNeedsInputJob(t, initialDB, "stdio-pinned-answer", "Initial question")
	seedNeedsInputJob(t, redirectedDB, "stdio-pinned-answer", "Redirected question")
	t.Setenv("PANDORX_DB", initialDB)
	dbPath := workerDBPath(workspace)
	runnerCalled := false
	session := &jobStdioSession{
		workspace:    workspace,
		dbPath:       dbPath,
		diagnostics:  io.Discard,
		subscription: &jobSubscription{jobID: "stdio-pinned-answer"},
		ensureRunner: func(_ context.Context, gotWorkspace, gotDBPath string) error {
			if gotWorkspace != workspace || gotDBPath != initialDB {
				return fmt.Errorf("runner context = %q, %q; want %q, %q", gotWorkspace, gotDBPath, workspace, initialDB)
			}
			runnerCalled = true
			return nil
		},
	}
	t.Setenv("PANDORX_DB", redirectedDB)

	request := jobRPCRequest{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`"answer"`),
		IDText:  "answer",
		Method:  "jobs/answer",
		Params: mustJSON(t, map[string]any{
			"protocol": "pandorx.job-subscription", "version": 1, "type": "answer",
			"request_id": "answer", "job_id": "stdio-pinned-answer", "answer": "continue",
		}),
	}
	result, rpcErr := session.handle(context.Background(), request)
	if rpcErr != nil {
		t.Fatalf("answer using captured database = %#v", rpcErr)
	}
	if !runnerCalled || result.(map[string]any)["type"] != "answer_accepted" {
		t.Fatalf("answer result = %#v, runner called = %t", result, runnerCalled)
	}
	initial := getJob(t, initialDB, "stdio-pinned-answer")
	redirected := getJob(t, redirectedDB, "stdio-pinned-answer")
	if initial.State != "queued" || initial.UserAnswer != "continue" || redirected.State != "needs_input" || redirected.UserAnswer != "" {
		t.Fatalf("initial DB state = %q/%q; redirected DB state = %q/%q", initial.State, initial.UserAnswer, redirected.State, redirected.UserAnswer)
	}
	events, err := listDurableJobEventsFromDB(context.Background(), session.dbPath, "stdio-pinned-answer", 0, jobStdioEventPollLimit)
	if err != nil || len(events) == 0 || events[len(events)-1].State != "queued" {
		t.Fatalf("poll from captured database = %+v, error = %v", events, err)
	}
}

func TestJobStdioRejectsOtherJobsAndSecondActiveSubscription(t *testing.T) {
	workspace := t.TempDir()
	dbPath := filepath.Join(workspace, "jobs.db")
	t.Setenv("PANDORX_DB", dbPath)
	seedNeedsInputJob(t, dbPath, "stdio-owner-job", "Owner question")
	seedNeedsInputJob(t, dbPath, "stdio-other-job", "Other question")
	process := startJobStdioProcess(t, workspace, dbPath)
	defer process.stop(t)

	process.send(t, map[string]any{
		"jsonrpc": "2.0", "id": "owner-sub", "method": "jobs/subscribe",
		"params": map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "subscribe", "request_id": "owner-sub", "job_id": "stdio-owner-job", "after_cursor": 0},
	})
	if process.response(t, "owner-sub")["result"] == nil {
		t.Fatal("owner subscription was not accepted")
	}

	for _, test := range []struct {
		id, method, kind, jobID, wantCode string
		params                            map[string]any
	}{
		{id: "second-sub", method: "jobs/subscribe", kind: "subscribe", jobID: "stdio-other-job", wantCode: "subscription_exists", params: map[string]any{"after_cursor": 0}},
		{id: "other-checkpoint", method: "jobs/checkpoint", kind: "checkpoint", jobID: "stdio-other-job", wantCode: "subscription_not_found"},
		{id: "other-answer", method: "jobs/answer", kind: "answer", jobID: "stdio-other-job", wantCode: "subscription_not_found", params: map[string]any{"answer": "unauthorized"}},
		{id: "other-close", method: "jobs/close", kind: "close", jobID: "stdio-other-job", wantCode: "subscription_not_found"},
	} {
		params := map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": test.kind, "request_id": test.id, "job_id": test.jobID}
		for key, value := range test.params {
			params[key] = value
		}
		process.send(t, map[string]any{"jsonrpc": "2.0", "id": test.id, "method": test.method, "params": params})
		response := process.response(t, test.id)
		failure, ok := response["error"].(map[string]any)
		data, _ := failure["data"].(map[string]any)
		appError, _ := data["error"].(map[string]any)
		if !ok || appError["code"] != test.wantCode {
			t.Fatalf("%s response = %#v, want error %q", test.id, response, test.wantCode)
		}
	}

	for _, jobID := range []string{"stdio-owner-job", "stdio-other-job"} {
		job := getJob(t, dbPath, jobID)
		if job.State != "needs_input" || job.UserAnswer != "" {
			t.Fatalf("job %s after cross-job requests = state %q answer %q", jobID, job.State, job.UserAnswer)
		}
	}
	process.send(t, map[string]any{
		"jsonrpc": "2.0", "id": "owner-close", "method": "jobs/close",
		"params": map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "close", "request_id": "owner-close", "job_id": "stdio-owner-job"},
	})
	if process.response(t, "owner-close")["result"] == nil {
		t.Fatal("owner subscription did not close")
	}
	process.closeInput(t)
	process.wait(t)
}

func TestJobStdioPollBatchIsLimitedTo1000Events(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "jobs.db")
	const jobID = "stdio-poll-limit"
	seedNeedsInputJob(t, dbPath, jobID, "Synthetic question")
	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.DB.Begin()
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	statement, err := tx.Prepare(`INSERT INTO delegation_group_events
		(group_id, kind, job_id, state, actor, cause_code, lease_generation, created_at)
		VALUES ('', 'job_state', ?, 'needs_input', 'test', 'synthetic', 0, ?)`)
	if err != nil {
		tx.Rollback()
		db.Close()
		t.Fatal(err)
	}
	for i := 0; i < jobStdioEventPollLimit+1; i++ {
		if _, err := statement.Exec(jobID, time.Now().UTC()); err != nil {
			statement.Close()
			tx.Rollback()
			db.Close()
			t.Fatalf("insert synthetic event %d: %v", i, err)
		}
	}
	if err := statement.Close(); err != nil {
		tx.Rollback()
		db.Close()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	events, err := listDurableJobEventsFromDB(context.Background(), dbPath, jobID, 0, jobStdioEventPollLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1000 {
		t.Fatalf("first poll returned %d events, want 1000", len(events))
	}
	remaining, err := listDurableJobEventsFromDB(context.Background(), dbPath, jobID, events[len(events)-1].Cursor, jobStdioEventPollLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) == 0 || len(remaining) > jobStdioEventPollLimit || remaining[0].Cursor <= events[len(events)-1].Cursor {
		t.Fatalf("next poll events = %d, first cursor = %d after %d", len(remaining), remaining[0].Cursor, events[len(events)-1].Cursor)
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
		dbPath:       dbPath,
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
	if err := resumeJobInputCheckpoint(context.Background(), nil, "job", "answer", []string{"choice"}, "", project.AnswerSurfaceCLI); !errors.Is(err, errJobAnswerInvalid) {
		t.Fatalf("answer with selections error = %v, want invalid-answer error", err)
	}
}

type failingJobStdioWriter struct{}

var errJobStdioPipeClosed = errors.New("test pipe closed")

type envChangingReader struct {
	reader io.Reader
	name   string
	value  string
	once   sync.Once
}

func (r *envChangingReader) Read(data []byte) (int, error) {
	r.once.Do(func() { _ = os.Setenv(r.name, r.value) })
	return r.reader.Read(data)
}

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
	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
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
	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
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

func TestJobStdioAnswerReplaysTheSameRequestID(t *testing.T) {
	workspace := t.TempDir()
	dbPath := workerDBPath(workspace)
	t.Setenv("PANDORX_DB", dbPath)
	seedNeedsInputJob(t, dbPath, "stdio-replay", "Choose a mode")
	session := &jobStdioSession{
		workspace: workspace, dbPath: dbPath, diagnostics: io.Discard,
		subscription: &jobSubscription{jobID: "stdio-replay"},
		ensureRunner: func(context.Context, string, string) error { return nil },
	}
	request := jobRPCRequest{
		JSONRPC: "2.0", ID: json.RawMessage(`"answer-1"`), IDText: "answer-1", Method: "jobs/answer",
		Params: mustJSON(t, map[string]any{
			"protocol": "pandorx.job-subscription", "version": 1, "type": "answer",
			"request_id": "answer-1", "job_id": "stdio-replay", "answer": "continue",
		}),
	}
	first, rpcErr := session.handle(context.Background(), request)
	if rpcErr != nil {
		t.Fatalf("first answer: %#v", rpcErr)
	}
	second, rpcErr := session.handle(context.Background(), request)
	if rpcErr != nil {
		t.Fatalf("replayed answer: %#v", rpcErr)
	}
	if first.(map[string]any)["already_answered"] != nil || second.(map[string]any)["already_answered"] != true {
		t.Fatalf("first = %#v, replay = %#v; want the replay marked", first, second)
	}
	events, err := listDurableJobEventsFromDB(context.Background(), dbPath, "stdio-replay", 0, jobStdioEventPollLimit)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	humanAnswers := 0
	for _, event := range events {
		if event.CauseCode == project.JobEventCauseHumanAnswer {
			humanAnswers++
		}
	}
	if humanAnswers != 1 {
		t.Fatalf("human answer events = %d, want one", humanAnswers)
	}
}
