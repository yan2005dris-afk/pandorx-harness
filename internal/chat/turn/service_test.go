package turn

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/config"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// fakeRoles is a catalog with a fixed answer.
type fakeRoles struct {
	profiles []capabilities.AgentProfile
	err      error
}

func (r fakeRoles) List(context.Context) ([]capabilities.AgentProfile, error) {
	return r.profiles, r.err
}

// fakeCapabilities is a capability catalog with fixed answers.
type fakeCapabilities struct {
	skills  []capabilities.Skill
	servers []capabilities.MCPServer
}

func (c fakeCapabilities) ListSkills(context.Context) ([]capabilities.Skill, error) {
	return c.skills, nil
}

func (c fakeCapabilities) ListMCPServers(context.Context) ([]capabilities.MCPServer, error) {
	return c.servers, nil
}

// workspaceProvider is a Provider that reads the workspace and remembers what
// it was asked.
type workspaceProvider struct {
	received runner.ProviderRequest
	response runner.ProviderResponse
}

func (p *workspaceProvider) Name() string { return "fake" }

func (p *workspaceProvider) Complete(_ context.Context, req runner.ProviderRequest) (runner.ProviderResponse, error) {
	p.received = req
	return p.response, nil
}

func (p *workspaceProvider) CountChangedLines(_, _ string) int { return 0 }

func (p *workspaceProvider) ReadsWorkspace() bool { return true }

// streamingProvider is a Provider that also implements the optional streaming
// port: it hands its fragments to the consumer one by one.
type streamingProvider struct {
	workspaceProvider
	deltas []string
}

func (p *streamingProvider) CompleteStream(_ context.Context, req runner.ProviderRequest, onDelta func(string) error) (runner.ProviderResponse, error) {
	p.received = req
	for _, delta := range p.deltas {
		_ = onDelta(delta)
	}
	return p.response, nil
}

// testService wires a turn service with one provider and a one-model catalog.
func testService(t *testing.T, answer runner.Provider) Service {
	t.Helper()
	workspace := t.TempDir()
	store := config.NewConfigStoreFS(workspace)
	cfg := config.NewConfig()
	cfg.RoleAssignments = config.RoleAssignments{OrchestratorModel: "test-model"}
	cfg.CustomModels = []config.ModelCatalogEntry{{ID: "test-model", Provider: "claude", Agent: "claude"}}
	if err := store.Save(cfg); err != nil {
		t.Fatalf("save the configuration: %v", err)
	}
	return Service{
		Config:       config.NewConfigService(nil, store),
		Roles:        fakeRoles{profiles: []capabilities.AgentProfile{{ID: orchestratorRoleID}}},
		Capabilities: fakeCapabilities{},
		Workspace:    workspace,
		BuildProviders: func(string, *config.ConfigService) ([]runner.Provider, error) {
			return []runner.Provider{answer}, nil
		},
	}
}

// TestCompleteStreamsDeltasThroughTheOptionalPort proves the service uses the
// streaming port when the provider has it and the caller wants deltas.
func TestCompleteStreamsDeltasThroughTheOptionalPort(t *testing.T) {
	answer := &streamingProvider{
		workspaceProvider: workspaceProvider{response: runner.ProviderResponse{Output: "uno dos"}},
		deltas:            []string{"uno ", "dos"},
	}
	var got []string
	_, err := testService(t, answer).Complete(context.Background(), Request{
		Prompt:  "hola",
		OnDelta: func(delta string) { got = append(got, delta) },
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if strings.Join(got, "") != "uno dos" {
		t.Errorf("deltas = %#v, want the streamed fragments", got)
	}
}

// TestCompleteEmitsOneFinalDeltaWithoutTheStreamingPort proves the fallback:
// a provider that cannot stream still delivers its answer to the consumer,
// once.
func TestCompleteEmitsOneFinalDeltaWithoutTheStreamingPort(t *testing.T) {
	answer := &workspaceProvider{response: runner.ProviderResponse{Output: "respuesta completa"}}
	var got []string
	result, err := testService(t, answer).Complete(context.Background(), Request{
		Prompt:  "hola",
		OnDelta: func(delta string) { got = append(got, delta) },
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if len(got) != 1 || got[0] != "respuesta completa" {
		t.Errorf("deltas = %#v, want one final delta with the whole answer", got)
	}
	if result.Response.Output != "respuesta completa" {
		t.Errorf("response = %#v, want the provider answer", result.Response)
	}
}

// TestCapabilitySentenceTellsWhatTheProviderCanDo pins the sentence the
// orchestrator reads about its own capabilities.
//
// A provider that cannot read the project must not be left to answer from
// what it assumes the documentation says: that is how the orchestrator ended
// up explaining the roles of a project it had never read.
func TestCapabilitySentenceTellsWhatTheProviderCanDo(t *testing.T) {
	withWorkspace := capabilitySentence("base", true)
	if !strings.Contains(withWorkspace, "lee la documentación") {
		t.Errorf("the sentence does not tell the model it can read the project: %q", withWorkspace)
	}
	if !strings.Contains(withWorkspace, "base") {
		t.Errorf("the sentence dropped the prompt: %q", withWorkspace)
	}

	withoutWorkspace := capabilitySentence("base", false)
	if !strings.Contains(withoutWorkspace, "no puede leer los archivos") {
		t.Errorf("the sentence does not tell the model it cannot read the project: %q", withoutWorkspace)
	}
	if strings.Contains(withoutWorkspace, "lee la documentación") {
		t.Errorf("the sentence promises the documentation to a provider that cannot read it: %q", withoutWorkspace)
	}
}

// TestCapabilityRecordsSelectsTheOrchestratorTools proves the records carry
// only what the orchestrator profile references, out of the whole catalog.
func TestCapabilityRecordsSelectsTheOrchestratorTools(t *testing.T) {
	service := Service{
		Roles: fakeRoles{profiles: []capabilities.AgentProfile{
			{ID: "planner", SkillIDs: []string{"other"}},
			{ID: orchestratorRoleID, SkillIDs: []string{"s1", "s2"}, MCPServerIDs: []string{"m1"}, ToolAllowlist: []string{"read"}},
		}},
		Capabilities: fakeCapabilities{
			skills:  []capabilities.Skill{{ID: "s1"}, {ID: "s2"}, {ID: "other"}},
			servers: []capabilities.MCPServer{{ID: "m1"}, {ID: "other"}},
		},
	}

	records, err := service.capabilityRecords(context.Background())
	if err != nil {
		t.Fatalf("capability records: %v", err)
	}
	if records.Profile.ID != orchestratorRoleID {
		t.Errorf("profile = %q, want %q", records.Profile.ID, orchestratorRoleID)
	}
	if len(records.Skills) != 2 || records.Skills[0].ID != "s1" || records.Skills[1].ID != "s2" {
		t.Errorf("skills = %#v, want s1 and s2 in order", records.Skills)
	}
	if len(records.MCPServers) != 1 || records.MCPServers[0].ID != "m1" {
		t.Errorf("MCP servers = %#v, want only m1", records.MCPServers)
	}
	if len(records.ToolAllowlist) != 1 || records.ToolAllowlist[0] != "read" {
		t.Errorf("tool allowlist = %#v, want [read]", records.ToolAllowlist)
	}
}

// TestCompleteResolvesTheOrchestratorTurn proves the service resolves the
// role's model, builds its provider, fills the request and reports who
// answered: the behavior the TUI had before the extraction.
func TestCompleteResolvesTheOrchestratorTurn(t *testing.T) {
	workspace := t.TempDir()
	store := config.NewConfigStoreFS(workspace)
	cfg := config.NewConfig()
	cfg.RoleAssignments = config.RoleAssignments{OrchestratorModel: "test-model"}
	cfg.CustomModels = []config.ModelCatalogEntry{{ID: "test-model", Provider: "claude", Agent: "claude"}}
	if err := store.Save(cfg); err != nil {
		t.Fatalf("save the configuration: %v", err)
	}

	answer := &workspaceProvider{response: runner.ProviderResponse{Output: "hola de vuelta", TokensIn: 3}}
	built := ""
	service := Service{
		Config:       config.NewConfigService(nil, store),
		Roles:        fakeRoles{profiles: []capabilities.AgentProfile{{ID: orchestratorRoleID, SkillIDs: []string{"s1"}}}},
		Capabilities: fakeCapabilities{skills: []capabilities.Skill{{ID: "s1"}}},
		Workspace:    workspace,
		BuildProviders: func(name string, _ *config.ConfigService) ([]runner.Provider, error) {
			built = name
			return []runner.Provider{answer}, nil
		},
	}

	history := []runner.Turn{{ID: "t1", Role: "user", Content: "antes"}}
	result, err := service.Complete(context.Background(), Request{
		Prompt: "hola", History: history, SessionID: "session-1",
		SessionOwner: orchestration.SessionOwner{Kind: orchestration.SessionOwnerChat, ID: "cs_1"},
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}

	if built != "claude:"+orchestratorRoleID {
		t.Errorf("provider registry = %q, want the orchestrator alias of the model runtime", built)
	}
	if result.Provider != "claude" || result.Model != "test-model" || !result.ReadsWorkspace {
		t.Errorf("result = %#v, want claude/test-model with workspace reading", result)
	}
	if result.Response.Output != "hola de vuelta" || result.Response.TokensIn != 3 {
		t.Errorf("response = %#v, want the provider answer", result.Response)
	}

	req := answer.received
	if req.Provider != "claude" || req.Model != "test-model" || req.WorkspaceDir != workspace {
		t.Errorf("request = %#v, want the resolved provider, model and workspace", req)
	}
	if !strings.Contains(req.Prompt, "hola") || !strings.Contains(req.Prompt, "Tienes acceso al workspace") {
		t.Errorf("prompt = %q, want the person's message plus the workspace sentence", req.Prompt)
	}
	if req.CapabilityRecords == nil || req.CapabilityRecords.Profile.ID != orchestratorRoleID {
		t.Errorf("capability records = %#v, want the orchestrator profile", req.CapabilityRecords)
	}
	// The fake declares no session continuity: the service replays the
	// history and never sends the session id it cannot use (ADR 0044 D8).
	if req.SessionID != "" || len(req.History) != 1 || req.History[0].ID != "t1" {
		t.Errorf("session = %q history = %#v, want the replay path", req.SessionID, req.History)
	}
}

// TestCompleteRefusesAnUnknownModel keeps the typed error of the resolution:
// a role that names a model nobody serves is a failure, not a silent fallback.
func TestCompleteRefusesAnUnknownModel(t *testing.T) {
	workspace := t.TempDir()
	store := config.NewConfigStoreFS(workspace)
	cfg := config.NewConfig()
	cfg.RoleAssignments = config.RoleAssignments{OrchestratorModel: "nobody-serves-this"}
	if err := store.Save(cfg); err != nil {
		t.Fatalf("save the configuration: %v", err)
	}

	service := Service{
		Config:       config.NewConfigService(nil, store),
		Roles:        fakeRoles{},
		Capabilities: fakeCapabilities{},
	}
	_, err := service.Complete(context.Background(), Request{Prompt: "hola"})
	if err == nil || !strings.Contains(err.Error(), `unknown model "nobody-serves-this"`) {
		t.Fatalf("error = %v, want the unknown model refusal", err)
	}
}
