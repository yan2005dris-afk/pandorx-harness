package tui

import (
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// moveModelsCursor walks the checklist of the level the screen is on.
func (m *Model) moveModelsCursor(delta int) {
	switch m.Models.Level {
	case modelsLevelRoles:
		m.Models.Role = walkCursor(m.Models.Role, delta, len(modelRoles))
	case modelsLevelAgents:
		m.Models.Agent = walkCursor(m.Models.Agent, delta, len(m.Models.Offers))
		m.Models.AgentOffset, _, _ = window(m.Models.Agent, m.Models.AgentOffset, len(m.Models.Offers), m.modelsVisibleRows())
	case modelsLevelModels:
		models := m.filteredGroupedModels()
		m.Models.Model = walkCursor(m.Models.Model, delta, len(models))
		m.Models.ModelOffset, _, _ = window(m.Models.Model, m.Models.ModelOffset, len(models), m.modelsVisibleRows())
	case modelsLevelEffort:
		efforts := m.currentEfforts()
		m.Models.Effort = walkCursor(m.Models.Effort, delta, len(efforts))
	}
}

func (m Model) modelsVisibleRows() int {
	if m.Height <= 0 {
		return 10
	}
	rows := m.Height - 15
	if rows < 4 {
		return 4
	}
	if rows > 12 {
		return 12
	}
	return rows
}

// currentRole is the role the screen is configuring.
func (m Model) currentRole() string {
	if m.Models.Role < 0 || m.Models.Role >= len(modelRoles) {
		return ""
	}
	return modelRoles[m.Models.Role]
}

// currentAgent is the agent the cursor is on.
func (m Model) currentAgent() string {
	offer, ok := m.currentOffer()
	if !ok {
		return ""
	}
	return offer.Agent
}

// currentOffer is the agent the cursor is on.
func (m Model) currentOffer() (governance.AgentOffer, bool) {
	if m.Models.Agent < 0 || m.Models.Agent >= len(m.Models.Offers) {
		return governance.AgentOffer{}, false
	}
	return m.Models.Offers[m.Models.Agent], true
}

// currentModels are the models of the agent the cursor is on.
func (m Model) currentModels() []governance.ModelCatalogEntry {
	offer, ok := m.currentOffer()
	if !ok {
		return nil
	}
	return offer.Models
}

// currentGroupedModels returns grouped models for the current agent.
func (m Model) currentGroupedModels() []GroupedModel {
	return groupModelEntries(m.currentModels())
}

// filteredGroupedModels returns the grouped models matching the filter.
func (m Model) filteredGroupedModels() []GroupedModel {
	grouped := m.currentGroupedModels()
	query := strings.TrimSpace(strings.ToLower(m.Models.Filter.Value()))
	if query == "" {
		return grouped
	}
	var filtered []GroupedModel
	for _, gm := range grouped {
		if strings.Contains(strings.ToLower(gm.BaseID), query) ||
			strings.Contains(strings.ToLower(gm.DisplayName), query) {
			filtered = append(filtered, gm)
		}
	}
	return filtered
}

// selectedGroupedModel returns the currently focused GroupedModel in modelsLevelModels.
func (m Model) selectedGroupedModel() (GroupedModel, bool) {
	models := m.filteredGroupedModels()
	if m.Models.Model < 0 || m.Models.Model >= len(models) {
		return GroupedModel{}, false
	}
	return models[m.Models.Model], true
}

// currentEfforts returns the effort options for the currently selected grouped model.
func (m Model) currentEfforts() []EffortOption {
	gm, ok := m.selectedGroupedModel()
	if !ok {
		return nil
	}
	return gm.Efforts
}

// selectedEffort returns the currently focused EffortOption in modelsLevelEffort.
func (m Model) selectedEffort() (EffortOption, bool) {
	efforts := m.currentEfforts()
	if m.Models.Effort < 0 || m.Models.Effort >= len(efforts) {
		return EffortOption{}, false
	}
	return efforts[m.Models.Effort], true
}

// selectedModel is the model the cursor is on.
func (m Model) selectedModel() string {
	if m.Models.Level == modelsLevelEffort {
		if opt, ok := m.selectedEffort(); ok {
			return opt.Entry.ID
		}
	}
	if gm, ok := m.selectedGroupedModel(); ok {
		if !gm.HasEfforts() {
			return gm.Entry.ID
		}
	}
	models := m.currentModels()
	if m.Models.Model < 0 || m.Models.Model >= len(models) {
		return ""
	}
	return models[m.Models.Model].ID
}

// selectedEntry is the entry of the catalog the cursor is on.
func (m Model) selectedEntry() (governance.ModelCatalogEntry, bool) {
	if m.Models.Level == modelsLevelEffort {
		if opt, ok := m.selectedEffort(); ok {
			return opt.Entry, true
		}
	}
	if gm, ok := m.selectedGroupedModel(); ok {
		if !gm.HasEfforts() {
			return gm.Entry, true
		}
	}
	models := m.currentModels()
	if m.Models.Model < 0 || m.Models.Model >= len(models) {
		return governance.ModelCatalogEntry{}, false
	}
	return models[m.Models.Model], true
}

// selectedProvider is the runtime of the model the cursor is on.
func (m Model) selectedProvider() (string, bool) {
	if entry, ok := m.selectedEntry(); ok {
		return entry.Provider, true
	}
	models := m.currentModels()
	if m.Models.Model < 0 || m.Models.Model >= len(models) {
		return "", false
	}
	return models[m.Models.Model].Provider, true
}

// agentOfRole is the agent that runs the model the role has, and the first
// agent when the role has none.
func (m Model) agentOfRole() int {
	model := m.Models.Chosen[m.currentRole()]
	if model == "" {
		return 0
	}
	for i, offer := range m.Models.Offers {
		for _, entry := range offer.Models {
			if entry.ID == model {
				return i
			}
		}
	}
	return 0
}

// modelOfRole is the grouped model index the role has inside the agent the cursor is on.
func (m Model) modelOfRole() int {
	model := m.Models.Chosen[m.currentRole()]
	if model == "" {
		return 0
	}
	grouped := m.filteredGroupedModels()
	for i, gm := range grouped {
		if gm.BaseID == model || gm.Entry.ID == model {
			return i
		}
		for _, eff := range gm.Efforts {
			if eff.Entry.ID == model {
				return i
			}
		}
	}
	return 0
}

// effortOfRole is the effort index for the selected grouped model that matches the current role model.
func (m Model) effortOfRole() int {
	model := m.Models.Chosen[m.currentRole()]
	efforts := m.currentEfforts()
	for i, eff := range efforts {
		if eff.Entry.ID == model {
			return i
		}
	}
	return 0
}

// roleModel is the model the role uses, when the machine can offer it.
//
// A model that is not on offer — the credential behind it is gone — is a
// model nobody can run: the screen shows the role without it. The assignment
// stays on disk, because the machine still has it.
func (m Model) roleModel(role string) string {
	model := m.Models.Chosen[role]
	if model == "" || !m.offerHasModel(model) {
		return ""
	}
	return model
}

// offerHasModel says whether the offers hold the model.
func (m Model) offerHasModel(id string) bool {
	for _, offer := range m.Models.Offers {
		for _, entry := range offer.Models {
			if entry.ID == id {
				return true
			}
		}
	}
	return false
}

// agentHoldsTheRoleModel says whether the agent runs the model the role has.
func (m Model) agentHoldsTheRoleModel(offer governance.AgentOffer) bool {
	model := m.Models.Chosen[m.currentRole()]
	if model == "" {
		return false
	}
	for _, entry := range offer.Models {
		if entry.ID == model {
			return true
		}
	}
	return false
}

// chosenAssignments builds the role assignments from the choices.
func (m Model) chosenAssignments() (governance.RoleAssignments, error) {
	assignments := governance.RoleAssignments{}
	for role, chosen := range m.Models.Chosen {
		switch role {
		case "orchestrator":
			assignments.OrchestratorModel = chosen
		case "planner":
			assignments.PlannerModel = chosen
		case "implementer":
			assignments.ImplementerModel = chosen
		case "reviewer":
			assignments.ReviewerModel = chosen
		}
	}
	assignments.DirectFulfillment = m.Models.DirectFulfillment
	assignments.AllowModelOverride = m.Models.AllowModelOverride
	return assignments, nil
}

// chosenModels is the model each role uses, read from the assignments.
func chosenModels(assignments governance.RoleAssignments) map[string]string {
	chosen := map[string]string{}
	if assignments.OrchestratorModel != "" {
		chosen["orchestrator"] = assignments.OrchestratorModel
	}
	if assignments.PlannerModel != "" {
		chosen["planner"] = assignments.PlannerModel
	}
	if assignments.ImplementerModel != "" {
		chosen["implementer"] = assignments.ImplementerModel
	}
	if assignments.ReviewerModel != "" {
		chosen["reviewer"] = assignments.ReviewerModel
	}
	return chosen
}
