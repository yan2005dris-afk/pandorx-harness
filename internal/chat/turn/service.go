// Package turn runs one conversational turn of a role: it resolves the role's
// model and capabilities, asks its provider and reports who answered.
//
// It is the reusable half of the chat. The terminal and Studio need the same
// turn, and neither should own the resolution, so the logic lives here with
// ports of its own: the package knows no surface and imports no surface
// package. The inbound adapter wires the roles, the capabilities and the
// provider registry.
package turn

import (
	"context"
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/config"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// orchestratorRoleID is the id of the role that talks with the person.
const orchestratorRoleID = "orchestrator"

// Roles is the catalog of the roles, as a turn needs it: it only reads.
type Roles interface {
	// List returns the roles the catalog holds.
	List(ctx context.Context) ([]capabilities.AgentProfile, error)
}

// Capabilities is what a turn needs to know the tools of the role.
type Capabilities interface {
	// ListSkills returns the skills the catalog holds.
	ListSkills(ctx context.Context) ([]capabilities.Skill, error)
	// ListMCPServers returns the MCP servers the catalog holds.
	ListMCPServers(ctx context.Context) ([]capabilities.MCPServer, error)
}

// ProviderBuilder builds the providers configured for a role name.
//
// The provider registry is composed by the inbound adapter, which knows the
// surfaces and the configuration of the machine; the service asks for it
// instead of importing one. The signature is the one the adapters already
// expose, so wiring it is a reference and not an adapter of an adapter.
type ProviderBuilder func(name string, cfg *config.ConfigService) ([]runner.Provider, error)

// Request is one conversational turn in the terms of the service: no surface
// type travels in it.
type Request struct {
	// Prompt is what the person wrote, already wrapped by the surface.
	Prompt string
	// History carries the prior turns, for providers without a session.
	History []runner.Turn
	// SessionID is the provider session the conversation continues, when
	// the chat holds one.
	SessionID string
	// StoredSession is the durable identity of SessionID. The adapter
	// verifies it before resuming and never sends a handle of another
	// owner, provider or model (ADR 0048 D4).
	StoredSession *orchestration.ProviderSession
	// SessionOwner is the durable owner of the session.
	SessionOwner orchestration.SessionOwner
	// OnDelta, when set, receives the answer as it is generated. A provider
	// that cannot stream delivers the whole answer in one final delta.
	OnDelta func(string)
}

// Result is the answer of one turn: what the provider said, who answered and
// what it can do.
type Result struct {
	// Response is what the provider answered.
	Response runner.ProviderResponse
	// Provider and Model identify who answered.
	Provider string
	Model    string
	// ReadsWorkspace reports that the provider can read the files of the
	// project. A provider that cannot is told so, instead of being left to
	// invent what the documentation says.
	ReadsWorkspace bool
}

// Service answers the turns of the orchestrator role.
//
// The model and the capabilities are resolved on every turn: the person can
// change the role's model from the chat itself, and the next turn has to
// answer with the new one.
type Service struct {
	Config       *config.ConfigService
	Roles        Roles
	Capabilities Capabilities
	Workspace    string
	// BuildProviders builds the provider registry of a role. The adapter
	// wires it: the service does not own the provider composition.
	BuildProviders ProviderBuilder
}

// Complete answers one conversational turn of the orchestrator.
func (s Service) Complete(ctx context.Context, req Request) (Result, error) {
	assignments, err := s.Config.GetRoleAssignments(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("read the role assignments: %w", err)
	}
	catalog, err := s.Config.GetCombinedCatalog(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("read the model catalog: %w", err)
	}
	model, found := lookupModel(catalog, assignments.OrchestratorModel)
	if !found {
		return Result{}, fmt.Errorf("the orchestrator role references unknown model %q", assignments.OrchestratorModel)
	}
	if !config.RuntimeHasAdapter(model.Provider) {
		return Result{}, fmt.Errorf("the selected %s model %q has no run_flow adapter yet", model.Provider, model.ID)
	}
	if s.BuildProviders == nil {
		return Result{}, fmt.Errorf("configure the orchestrator provider: no provider registry is wired")
	}
	providers, err := s.BuildProviders(model.Provider+":"+orchestratorRoleID, s.Config)
	if err != nil {
		return Result{}, fmt.Errorf("configure the orchestrator provider: %w", err)
	}
	if len(providers) == 0 {
		return Result{}, fmt.Errorf("no provider is configured for %q", model.Provider)
	}

	records, err := s.capabilityRecords(ctx)
	if err != nil {
		return Result{}, err
	}

	// What the provider can do is decided here, where the provider is
	// known: the chat does not know it, and the model must not be told it
	// can read the project when it cannot.
	readsWorkspace := false
	if reader, ok := providers[0].(runner.WorkspaceReader); ok {
		readsWorkspace = reader.ReadsWorkspace()
	}

	providerReq := runner.ProviderRequest{
		Provider:          model.Provider,
		Model:             model.ID,
		WorkspaceDir:      s.Workspace,
		CapabilityRecords: &records,
		Prompt:            capabilitySentence(req.Prompt, readsWorkspace),
		SessionID:         req.SessionID,
		SessionOwner:      req.SessionOwner,
		StoredSession:     req.StoredSession,
		History:           req.History,
	}
	// Resume or replay is decided once, by the declaration of the adapter
	// (ADR 0044 D8), also in the chat.
	path := runner.ChooseSessionPath(providers[0], providerReq.SessionID, providerReq.History)
	if path.SessionID != "" && providerReq.StoredSession != nil {
		// A stored handle is verified against its owner, provider and
		// model before it is sent: a mismatch is a typed refusal, never
		// a silent new session (ADR 0048 D4).
		id, err := orchestration.ResolveProviderSession(providerReq.SessionOwner,
			orchestration.ProviderRef{Provider: model.Provider, Model: model.ID}, providerReq.StoredSession, true)
		if err != nil {
			return Result{}, err
		}
		path.SessionID = id
	}
	providerReq.SessionID, providerReq.History = path.SessionID, path.History

	var resp runner.ProviderResponse
	if streamer, ok := providers[0].(runner.StreamingProvider); ok && req.OnDelta != nil {
		resp, err = streamer.CompleteStream(ctx, providerReq, func(delta string) error {
			req.OnDelta(delta)
			return nil
		})
	} else {
		resp, err = providers[0].Complete(ctx, providerReq)
		if err == nil && req.OnDelta != nil {
			// No streaming port: the consumer still gets the answer, once.
			req.OnDelta(resp.Output)
		}
	}
	if err != nil {
		return Result{}, err
	}
	return Result{
		Response: resp, Provider: model.Provider, Model: model.ID, ReadsWorkspace: readsWorkspace,
	}, nil
}

// capabilitySentence tells the orchestrator what its provider can do.
//
// A provider that cannot read the project must not be left to answer from
// what it assumes the documentation says: that is how the orchestrator ended
// up explaining the roles of a project it had never read.
func capabilitySentence(prompt string, readsWorkspace bool) string {
	if readsWorkspace {
		return prompt + "\n\nTienes acceso al workspace: lee la documentación del proyecto antes de afirmar cómo funciona."
	}
	return prompt + "\n\nTu proveedor no puede leer los archivos del workspace: no afirmes qué dice la documentación del proyecto; decí qué no sabés y de qué fuente hablas."
}

// capabilityRecords are the skills and the MCP servers of the orchestrator
// role: what the provider materializes so the orchestrator can work on the
// project instead of talking about it.
func (s Service) capabilityRecords(ctx context.Context) (runner.CapabilityRecords, error) {
	profiles, err := s.Roles.List(ctx)
	if err != nil {
		return runner.CapabilityRecords{}, fmt.Errorf("read the role catalog: %w", err)
	}
	var profile capabilities.AgentProfile
	for _, candidate := range profiles {
		if candidate.ID == orchestratorRoleID {
			profile = candidate
			break
		}
	}
	if profile.ID == "" {
		return runner.CapabilityRecords{}, fmt.Errorf("the catalog holds no %q role", orchestratorRoleID)
	}
	skills, err := s.Capabilities.ListSkills(ctx)
	if err != nil {
		return runner.CapabilityRecords{}, fmt.Errorf("read the skills: %w", err)
	}
	servers, err := s.Capabilities.ListMCPServers(ctx)
	if err != nil {
		return runner.CapabilityRecords{}, fmt.Errorf("read the MCP servers: %w", err)
	}
	return runner.SelectCapabilityRecords(profile, skills, servers), nil
}

// lookupModel finds a model of the catalog by its id.
func lookupModel(catalog []config.ModelCatalogEntry, id string) (config.ModelCatalogEntry, bool) {
	for _, entry := range catalog {
		if entry.ID == id {
			return entry, true
		}
	}
	return config.ModelCatalogEntry{}, false
}
