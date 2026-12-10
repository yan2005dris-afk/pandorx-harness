package tui

import (
	"context"
	"fmt"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// RoleBlock says what keeps a role from running.
type RoleBlock struct {
	// Role is the role that cannot run.
	Role string
	// Model is the id the role points at.
	Model string
	// Provider is the runtime of that model, when the catalog knows it.
	Provider string
	// Reason says why the role cannot run.
	Reason string
}

const (
	// BlockUnknownModel is the block of a role whose id the catalog does
	// not know: the runtime is deduced from the catalog, and there is no
	// entry to deduce it from.
	BlockUnknownModel = "unknown-model"
	// BlockMissingCredential is the block of a role whose runtime asks for
	// a key the machine does not have.
	BlockMissingCredential = "missing-credential"
	// BlockNoAdapter is the block of a role whose runtime pandorx cannot
	// execute. A credential would not change that.
	BlockNoAdapter = "no-adapter"
)

// syncRoleAgents refreshes the agent labels in the chat monitor steps
// based on the configured RoleAssignments and ProviderModes.
func (m *Model) syncRoleAgents() {
	if m.Config == nil || len(m.Chat.Steps) < 3 {
		return
	}
	ctx := context.Background()
	assignments, err := m.Config.GetRoleAssignments(ctx)
	if err != nil {
		return
	}
	catalog, err := m.Config.GetCombinedCatalog(ctx)
	if err != nil {
		return
	}
	known := make(map[string]governance.ModelCatalogEntry, len(catalog))
	for _, entry := range catalog {
		known[entry.ID] = entry
	}

	formatAgent := func(modelID string) string {
		if modelID == "" {
			return ""
		}
		entry, ok := known[modelID]
		providerName := entry.Provider
		if providerName == "" {
			providerName = modelID
		}
		mode, _ := m.Config.GetProviderMode(ctx, entry.Provider)
		modeTag := ""
		if mode == "cli" {
			modeTag = " [CLI]"
		} else if mode == "api" {
			modeTag = " [API]"
		}
		if ok && entry.DisplayName != "" && entry.DisplayName != modelID {
			return fmt.Sprintf("%s (%s)%s", entry.DisplayName, providerName, modeTag)
		}
		return fmt.Sprintf("%s%s", modelID, modeTag)
	}

	if agent := formatAgent(assignments.OrchestratorModel); agent != "" {
		m.Chat.Steps[0].Agent = agent
	}
	if agent := formatAgent(assignments.ImplementerModel); agent != "" {
		m.Chat.Steps[1].Agent = agent
	}
	if agent := formatAgent(assignments.ReviewerModel); agent != "" {
		m.Chat.Steps[2].Agent = agent
	}
}

// roleBlocks says what keeps the roles from running.
//
// The rule is per role. A runtime that carries its own session —Antigravity,
// Codex— asks for no credential, and a machine with only Antigravity has
// everything the flow needs. A runtime that asks for one needs the key the
// machine does not have, and the person has to be told which key and how to
// enter it.
//
// A configuration that cannot be read leaves the flow to report the failure:
// the gate says what it knows, and it does not guess.
func (m Model) roleBlocks() []RoleBlock {
	if m.Config == nil {
		return nil
	}
	ctx := context.Background()
	assignments, err := m.Config.GetRoleAssignments(ctx)
	if err != nil {
		return nil
	}
	catalog, err := m.Config.GetCombinedCatalog(ctx)
	if err != nil {
		return nil
	}
	known := make(map[string]governance.ModelCatalogEntry, len(catalog))
	for _, entry := range catalog {
		known[entry.ID] = entry
	}
	roles := []struct{ role, model string }{
		{"orchestrator", assignments.OrchestratorModel},
		{"implementer", assignments.ImplementerModel},
		{"reviewer", assignments.ReviewerModel},
	}
	var blocks []RoleBlock
	for _, item := range roles {
		if item.model == "" {
			continue
		}
		entry, ok := known[item.model]
		if !ok {
			blocks = append(blocks, RoleBlock{Role: item.role, Model: item.model, Reason: BlockUnknownModel})
			continue
		}
		if !governance.RuntimeHasAdapter(entry.Provider) {
			// A runtime without an adapter cannot run, with a key or
			// without one: the key would change nothing.
			blocks = append(blocks, RoleBlock{
				Role:     item.role,
				Model:    item.model,
				Provider: entry.Provider,
				Reason:   BlockNoAdapter,
			})
			continue
		}
		credential, needed := governance.CredentialFor(entry.Provider)
		if !needed {
			continue
		}
		key, err := m.Config.GetAPIKey(ctx, credential)
		if err != nil || key == "" {
			blocks = append(blocks, RoleBlock{
				Role:     item.role,
				Model:    item.model,
				Provider: entry.Provider,
				Reason:   BlockMissingCredential,
			})
		}
	}
	return blocks
}

// blockMessage says what keeps a role from running, and what to do about it.
func blockMessage(block RoleBlock) string {
	switch block.Reason {
	case BlockMissingCredential:
		return fmt.Sprintf("el rol %s usa %s y no hay API key de %s: ingrésala con \"pandorx config set-key %s <clave>\" o elige otro modelo para ese rol en /modelos",
			block.Role, block.Model, block.Provider, block.Provider)
	case BlockNoAdapter:
		return fmt.Sprintf("el rol %s usa %s y ese runtime todavía no tiene adapter de ejecución: elige otro modelo para ese rol en /modelos",
			block.Role, block.Model)
	default:
		return fmt.Sprintf("el rol %s apunta a %q, que no está en el catálogo: elige otro modelo para ese rol en /modelos",
			block.Role, block.Model)
	}
}

// blockStatus is the short line the chat shows about a blocked role.
func blockStatus(block RoleBlock) string {
	switch block.Reason {
	case BlockMissingCredential:
		return "Falta la API key de " + block.Provider + "."
	case BlockNoAdapter:
		return "El runtime del rol " + block.Role + " no se puede ejecutar."
	default:
		return "El modelo del rol " + block.Role + " no existe."
	}
}
