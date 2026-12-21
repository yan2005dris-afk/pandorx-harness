package capabilities

import (
	"fmt"
	"slices"
	"strings"
)

// CapabilityPreset identifies a predefined selection from the capability catalog.
type CapabilityPreset string

const (
	PresetRecommended CapabilityPreset = "recommended"
	PresetMinimal     CapabilityPreset = "minimal"
	PresetFrontendUI  CapabilityPreset = "frontend-ui"
	PresetBackendDB   CapabilityPreset = "backend-db"
	PresetFull        CapabilityPreset = "full"
)

func ParseCapabilityPreset(name string) (CapabilityPreset, error) {
	preset := CapabilityPreset(strings.TrimSpace(name))
	switch preset {
	case PresetRecommended, PresetMinimal, PresetFrontendUI, PresetBackendDB, PresetFull:
		return preset, nil
	default:
		return "", fmt.Errorf("unknown capability preset %q (choose recommended, minimal, frontend-ui, backend-db, or full)", name)
	}
}

// CapabilitySelection lists the available capabilities selected by a preset.
type CapabilitySelection struct {
	MCPServers []string
	Skills     []string
}

func (p CapabilityPreset) Resolve(servers []MCPServer, skills []Skill) CapabilitySelection {
	coreSkills := []string{"rtk"}
	for _, skill := range ModularSkills() {
		coreSkills = append(coreSkills, skill.ID)
	}
	serverIDs := []string{}
	switch p {
	case PresetFrontendUI:
		serverIDs = append(serverIDs, "context7")
		coreSkills = append(coreSkills, "impeccable", "better-ui")
	case PresetBackendDB:
		serverIDs = append(serverIDs, "dbhub", "codegraph", "context7")
	}

	var result CapabilitySelection
	for _, server := range servers {
		if p.includes(server.ID, server.Recommended, serverIDs) && !slices.Contains(result.MCPServers, server.ID) {
			result.MCPServers = append(result.MCPServers, server.ID)
		}
	}
	for _, skill := range skills {
		if p.includes(skill.ID, skill.Recommended, coreSkills) && !slices.Contains(result.Skills, skill.ID) {
			result.Skills = append(result.Skills, skill.ID)
		}
	}
	return result
}

func (p CapabilityPreset) includes(id string, recommended bool, curated []string) bool {
	switch p {
	case PresetFull:
		return true
	case PresetRecommended:
		return recommended
	case PresetMinimal, PresetFrontendUI, PresetBackendDB:
		return slices.Contains(curated, id)
	default:
		return false
	}
}
