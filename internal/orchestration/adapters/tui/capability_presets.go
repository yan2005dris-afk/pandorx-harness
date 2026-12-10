package tui

import (
	"slices"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

const capabilityPresetHelp = "Presets  [1] recommended  [2] minimal  [3] frontend-ui\n         [4] backend-db  [5] full"

func (m *Model) chooseCapabilityPreset(key string) bool {
	switch key {
	case "1":
		m.capabilityPreset = governance.PresetRecommended
	case "2":
		m.capabilityPreset = governance.PresetMinimal
	case "3":
		m.capabilityPreset = governance.PresetFrontendUI
	case "4":
		m.capabilityPreset = governance.PresetBackendDB
	case "5":
		m.capabilityPreset = governance.PresetFull
	default:
		return false
	}
	selection := m.capabilityPreset.Resolve(m.MCPServers.Servers, m.Skills.Skills)
	if !m.MCPServers.manageOnly {
		selectPresetIDs(&m.MCPServers.Checklist, selection.MCPServers)
	}
	if !m.Skills.manageOnly {
		selectPresetIDs(&m.Skills.Checklist, selection.Skills)
	}
	return true
}

func selectPresetIDs(checklist *Checklist, ids []string) {
	selected := make(map[string]bool, len(checklist.IDs))
	for _, id := range checklist.IDs {
		selected[id] = slices.Contains(ids, id)
	}
	checklist.Selected = selected
}
