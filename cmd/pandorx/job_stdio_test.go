package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strings"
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
