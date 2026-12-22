// Package config projects the configuration of the machine and the workspace
// for clients that cannot import internal packages, such as Studio.
//
// It bridges the configuration service: it reads ids, labels, prices and
// availability, and assigns the model of a role, but it never returns
// credentials. The machine configuration lives in ~/.pandorx/config.json and
// the workspace configuration in <workspace>/.pandorx/config.json.
package config

import (
	"context"
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/config"
)

// Model is one model of the catalog as Studio shows it.
type Model struct {
	ID               string   `json:"id"`
	DisplayName      string   `json:"displayName"`
	RecommendedRoles []string `json:"recommendedRoles"`
	InputPerMTok     float64  `json:"inputPerMTok"`
	OutputPerMTok    float64  `json:"outputPerMTok"`
	// Available reports whether pandorx can execute the model's runtime.
	Available bool `json:"available"`
}

// Provider groups the catalog models by the runtime that executes them.
type Provider struct {
	ID         string  `json:"id"`
	Label      string  `json:"label"`
	HasAdapter bool    `json:"hasAdapter"`
	Models     []Model `json:"models"`
}

// Role is one Pandorx role with the model it effectively runs.
type Role struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Model     string `json:"model"`
	Provider  string `json:"provider"`
	Available bool   `json:"available"`
}

// Catalog is the whole projection: providers with their models and the
// role-to-model mapping.
type Catalog struct {
	Providers []Provider `json:"providers"`
	Roles     []Role     `json:"roles"`
}

// openService composes the configuration of the machine and of the workspace.
// An empty workspace reads the configuration of the current directory.
func openService(workspace string) (*config.ConfigService, error) {
	if workspace == "" {
		workspace = "."
	}
	machine, err := config.NewMachineConfigStoreFS("")
	if err != nil {
		return nil, fmt.Errorf("providers: the configuration of the machine: %w", err)
	}
	return config.NewConfigService(machine, config.NewConfigStoreFS(workspace)), nil
}

// Read projects the catalog and the role assignments.
func Read(workspace string) (Catalog, error) {
	service, err := openService(workspace)
	if err != nil {
		return Catalog{}, err
	}
	ctx := context.Background()
	models, err := service.GetCombinedCatalog(ctx)
	if err != nil {
		return Catalog{}, fmt.Errorf("providers: read the model catalog: %w", err)
	}
	assignments, err := service.GetRoleAssignments(ctx)
	if err != nil {
		return Catalog{}, fmt.Errorf("providers: read the role assignments: %w", err)
	}
	return Catalog{Providers: groupByProvider(models), Roles: projectRoles(models, assignments)}, nil
}

// AssignRoleModel persists the model of one role in the machine configuration
// and returns the updated projection.
//
// Only the configured assignments are read, never the effective ones: a role
// nobody chose is not written with its default. The assignment is validated
// against the combined catalog before it is saved.
func AssignRoleModel(workspace, role, modelID string) (Catalog, error) {
	service, err := openService(workspace)
	if err != nil {
		return Catalog{}, err
	}
	ctx := context.Background()
	models, err := service.GetCombinedCatalog(ctx)
	if err != nil {
		return Catalog{}, fmt.Errorf("providers: read the model catalog: %w", err)
	}
	knownModel := false
	for _, entry := range models {
		if entry.ID == modelID {
			knownModel = true
			break
		}
	}
	if !knownModel {
		return Catalog{}, fmt.Errorf("providers: the model %q is not in the catalog", modelID)
	}
	assignments, err := service.GetConfiguredRoleAssignments(ctx)
	if err != nil {
		return Catalog{}, fmt.Errorf("providers: read the role assignments: %w", err)
	}
	assigned := false
	for _, candidate := range roleOrder {
		if candidate.id == role {
			candidate.set(&assignments, modelID)
			assigned = true
			break
		}
	}
	if !assigned {
		return Catalog{}, fmt.Errorf("providers: unknown role %q", role)
	}
	if err := service.SetRoleAssignments(ctx, assignments); err != nil {
		return Catalog{}, fmt.Errorf("providers: assign the model: %w", err)
	}
	return Read(workspace)
}

// groupByProvider keeps the order of the catalog and groups its models by the
// runtime they run on.
func groupByProvider(models []config.ModelCatalogEntry) []Provider {
	out := []Provider{}
	index := map[string]int{}
	for _, entry := range models {
		pos, seen := index[entry.Provider]
		if !seen {
			label := entry.Provider
			if desc, known := config.Provider(entry.Provider); known {
				label = desc.DisplayName
			}
			pos = len(out)
			index[entry.Provider] = pos
			out = append(out, Provider{ID: entry.Provider, Label: label, HasAdapter: config.RuntimeHasAdapter(entry.Provider)})
		}
		// A model without recommended roles projects as an empty list, never
		// as null: clients iterate it.
		roles := append([]string{}, entry.RecommendedRoles...)
		out[pos].Models = append(out[pos].Models, Model{
			ID: entry.ID, DisplayName: entry.DisplayName, RecommendedRoles: roles,
			InputPerMTok: entry.InputCostPerMToken, OutputPerMTok: entry.OutputCostPerMToken,
			Available: config.RuntimeHasAdapter(entry.Provider),
		})
	}
	return out
}

// roleOrder is the roles the agent catalog ships, in the order the setup shows
// them. The planner was folded into the orchestrator: its assignment survives
// in the configuration for compatibility but it is not an agent and is not
// projected.
var roleOrder = []struct {
	id    string
	label string
	model func(config.RoleAssignments) string
	set   func(*config.RoleAssignments, string)
}{
	{"orchestrator", "Orchestrator", func(r config.RoleAssignments) string { return r.OrchestratorModel }, func(r *config.RoleAssignments, m string) { r.OrchestratorModel = m }},
	{"implementer", "Implementer", func(r config.RoleAssignments) string { return r.ImplementerModel }, func(r *config.RoleAssignments, m string) { r.ImplementerModel = m }},
	{"reviewer", "Reviewer", func(r config.RoleAssignments) string { return r.ReviewerModel }, func(r *config.RoleAssignments, m string) { r.ReviewerModel = m }},
}

// projectRoles joins each effective assignment with the provider of its model,
// without reading any credential.
func projectRoles(models []config.ModelCatalogEntry, assignments config.RoleAssignments) []Role {
	providers := map[string]string{}
	for _, entry := range models {
		if _, seen := providers[entry.ID]; !seen {
			providers[entry.ID] = entry.Provider
		}
	}
	out := make([]Role, 0, len(roleOrder))
	for _, role := range roleOrder {
		model := role.model(assignments)
		provider := providers[model]
		out = append(out, Role{ID: role.id, Label: role.label, Model: model, Provider: provider, Available: config.RuntimeHasAdapter(provider)})
	}
	return out
}
