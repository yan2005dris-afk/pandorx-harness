package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// studioFixtureDir is the shared contract directory: the Go and TypeScript
// tests read the same files.
const studioFixtureDir = "../../docs/architecture/fixtures/studio-contracts"

// errorEnvelope is the `data` of a JSON-RPC error. The protocol has no
// production DTO for it yet, so the fixture test owns the shape.
type errorEnvelope struct {
	Protocol  string `json:"protocol"`
	Version   int    `json:"version"`
	Type      string `json:"type"`
	RequestID string `json:"request_id"`
	Error     struct {
		Code    string         `json:"code"`
		Details map[string]any `json:"details"`
	} `json:"error"`
}

func loadStudioFixture(t *testing.T, name string, target any) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(studioFixtureDir, name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	if target != nil {
		if err := json.Unmarshal(data, target); err != nil {
			t.Fatalf("decode fixture %s into %T: %v", name, target, err)
		}
	}
	return data
}

// TestStudioContractFixturesDecodeIntoGoDTOs is A47.1 on the Go side: every
// fixture in the shared directory decodes into its contract, every versioned
// fixture carries the schema the client expects, and a fixture without a case
// fails the test instead of being silently ignored.
func TestStudioContractFixturesDecodeIntoGoDTOs(t *testing.T) {
	entries, err := os.ReadDir(studioFixtureDir)
	if err != nil {
		t.Fatalf("read fixture directory: %v", err)
	}
	contracts := map[string]struct {
		target any
		schema string
	}{
		"task-read-v1.json":                 {target: &TaskDetail{}, schema: TaskDetailSchema},
		"run-read-v1.json":                  {target: &Run{}, schema: RunSchema},
		"conversation-read-v1.json":         {target: &Conversation{}, schema: ConversationSchema},
		"checkpoint-answer-request-v1.json": {target: &ProtocolParams{}},
		"checkpoint-answer-result-v1.json":  {target: &AnswerAccepted{}},
		"review-decision-request-v1.json":   {target: &ProtocolParams{}},
		"review-decision-result-v1.json":    {target: &ReviewDecisionResult{}, schema: ReviewDecisionResultSchema},
		"error-stale-version-v1.json":       {target: &errorEnvelope{}},
		"error-unauthorized-v1.json":        {target: &errorEnvelope{}},
	}
	if len(entries) != len(contracts) {
		t.Fatalf("%d fixtures on disk, %d Go contracts: add the missing case or document the fixture as aspirational", len(entries), len(contracts))
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		t.Run(name, func(t *testing.T) {
			contract, ok := contracts[name]
			if !ok {
				t.Fatalf("fixture %s has no Go contract: add a case or document it as aspirational", name)
			}
			data := loadStudioFixture(t, name, contract.target)

			var header struct {
				Schema string `json:"schema"`
			}
			if err := json.Unmarshal(data, &header); err != nil {
				t.Fatalf("read schema of %s: %v", name, err)
			}
			if contract.schema == "" {
				if header.Schema != "" {
					t.Fatalf("%s declares schema %q but has no versioned Go contract", name, header.Schema)
				}
			} else if header.Schema != contract.schema {
				t.Fatalf("%s schema = %q, want %q", name, header.Schema, contract.schema)
			}

			switch value := contract.target.(type) {
			case *Conversation:
				for i, message := range value.Messages {
					if message.Schema != MessageSchema {
						t.Fatalf("message %d schema = %q, want %q", i, message.Schema, MessageSchema)
					}
				}
			case *errorEnvelope:
				if value.Protocol != Protocol || value.Version != 1 || value.Type != "error" || value.RequestID == "" || value.Error.Code == "" {
					t.Fatalf("error envelope = %+v, want the job-subscription error data", value)
				}
			}
		})
	}
}

// TestUnknownStudioSchemaIsRejected proves the client refuses a fixture with
// an unknown major version instead of decoding it as if it were v1.
func TestUnknownStudioSchemaIsRejected(t *testing.T) {
	cases := []struct {
		name      string
		fixture   string
		newTarget func() any
		mutate    func(any)
		read      func(*Session) error
	}{
		{
			name: "task detail", fixture: "task-read-v1.json",
			newTarget: func() any { return &TaskDetail{} },
			mutate:    func(target any) { target.(*TaskDetail).Schema = "pandorx.studio.task/v2" },
			read: func(session *Session) error {
				_, err := session.Task(context.Background(), "example-feature")
				return err
			},
		},
		{
			name: "run", fixture: "run-read-v1.json",
			newTarget: func() any { return &Run{} },
			mutate:    func(target any) { target.(*Run).Schema = "pandorx.studio.run/v2" },
			read: func(session *Session) error {
				_, err := session.ReadRun(context.Background(), "run_00112233445566778899aabbccddeeff")
				return err
			},
		},
		{
			name: "conversation", fixture: "conversation-read-v1.json",
			newTarget: func() any { return &Conversation{} },
			mutate:    func(target any) { target.(*Conversation).Schema = "pandorx.studio.conversation/v2" },
			read: func(session *Session) error {
				_, err := session.ReadConversation(context.Background(), "cs_01HQ0000000000000000000002")
				return err
			},
		},
		{
			name: "review result", fixture: "review-decision-result-v1.json",
			newTarget: func() any { return &ReviewDecisionResult{} },
			mutate:    func(target any) { target.(*ReviewDecisionResult).Schema = "pandorx.studio.review_decision_result/v2" },
			read: func(session *Session) error {
				_, err := session.ReviewJob(context.Background(), ReviewDecisionRequest{Decision: "approve"})
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := tc.newTarget()
			loadStudioFixture(t, tc.fixture, target)
			tc.mutate(target)
			session := startFixtureSession(t, target)
			if err := tc.read(session); err == nil || !strings.Contains(err.Error(), "unexpected") {
				t.Fatalf("read with an unknown schema = %v, want an unexpected-schema error", err)
			}
		})
	}
}

// TestStudioContractsAcceptMissingOptionalFields removes every omitempty field
// from representative fixtures: the contracts must still decode and leave the
// zero values.
func TestStudioContractsAcceptMissingOptionalFields(t *testing.T) {
	taskData := loadStudioFixture(t, "task-read-v1.json", nil)
	var task map[string]any
	if err := json.Unmarshal(taskData, &task); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"chat_session_id", "lineage_id", "review_verdict", "plan_markdown", "subtasks"} {
		delete(task, field)
	}
	encoded, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	var detail TaskDetail
	if err := json.Unmarshal(encoded, &detail); err != nil {
		t.Fatalf("task without optional fields: %v", err)
	}
	if detail.PlanMarkdown != "" || detail.Subtasks != nil || detail.ChatSessionID != "" || detail.ReviewVerdict != "" {
		t.Fatalf("task optional fields = %+v, want zero values", detail)
	}

	reviewData := loadStudioFixture(t, "review-decision-result-v1.json", nil)
	var review map[string]any
	if err := json.Unmarshal(reviewData, &review); err != nil {
		t.Fatal(err)
	}
	delete(review, "command_id")
	transition, ok := review["transition"].(map[string]any)
	if !ok {
		t.Fatalf("transition = %T, want an object", review["transition"])
	}
	for _, field := range []string{"lineage_id", "lineage_state", "job_state", "approval_id", "task_slug", "task_status", "task_revision"} {
		delete(transition, field)
	}
	encoded, err = json.Marshal(review)
	if err != nil {
		t.Fatal(err)
	}
	var result ReviewDecisionResult
	if err := json.Unmarshal(encoded, &result); err != nil {
		t.Fatalf("review without optional fields: %v", err)
	}
	if result.CommandID != "" || result.Transition.ApprovalID != "" || result.Transition.TaskRevision != 0 || !result.Transition.Confirmed {
		t.Fatalf("review optional fields = %+v, want zero values and the confirmed flag", result)
	}
}

// serveFixtureBroker accepts one subscription and answers the next request
// with the given result.
func serveFixtureBroker(t *testing.T, conn net.Conn, jobID string, result any) {
	t.Helper()
	defer func() { _ = conn.Close() }()
	scanner := bufio.NewScanner(conn)
	encoder := json.NewEncoder(conn)
	if !scanner.Scan() {
		return
	}
	var subscribeFrame jobRPCRequest
	if json.Unmarshal(scanner.Bytes(), &subscribeFrame) != nil {
		return
	}
	var subscribe jobProtocolParams
	if json.Unmarshal(subscribeFrame.Params, &subscribe) != nil {
		return
	}
	_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: subscribeFrame.ID, Result: jobSubscriptionAccepted{
		Protocol: Protocol, Version: 1, Type: "accepted", RequestID: subscribe.RequestID,
		SubscriptionID: "sub-fixture", JobID: jobID, AfterCursor: 0,
	}})
	if !scanner.Scan() {
		return
	}
	var frame jobRPCRequest
	if json.Unmarshal(scanner.Bytes(), &frame) != nil {
		return
	}
	_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: frame.ID, Result: result})
}

// startFixtureSession connects a session to a broker that answers one request
// with result.
func startFixtureSession(t *testing.T, result any) *Session {
	t.Helper()
	workspace, dbPath := t.TempDir(), filepath.Join(t.TempDir(), "jobs.db")
	store, err := NewCursorStore(workspace, dbPath, "fixture-job", Protocol+"/1", "job_id")
	if err != nil {
		t.Fatal(err)
	}
	clientConn, serverConn := net.Pipe()
	session := NewSession(func(context.Context) (net.Conn, error) { return clientConn, nil }, store, "fixture-job")
	connected := make(chan struct{}, 1)
	session.OnState = func(state State) {
		if state == StateConnected {
			connected <- struct{}{}
		}
	}
	go serveFixtureBroker(t, serverConn, "fixture-job", result)
	if err := session.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Stop)
	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("the subscription never connected")
	}
	return session
}
