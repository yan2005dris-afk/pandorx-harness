package tui

import (
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// effortSuffixes defines standard reasoning / thinking effort suffixes in lowercase.
var effortSuffixes = []string{
	"-xhigh",
	"-high",
	"-medium",
	"-low",
}

// EffortOption represents a specific effort level variant of a base model.
type EffortOption struct {
	Level string // e.g., "low", "medium", "high", "xhigh"
	Entry governance.ModelCatalogEntry
}

// GroupedModel represents a base model entry that may contain multiple effort variants.
type GroupedModel struct {
	BaseID      string
	DisplayName string
	Efforts     []EffortOption
	Entry       governance.ModelCatalogEntry
}

// HasEfforts returns true if the grouped model has multiple effort options.
func (g GroupedModel) HasEfforts() bool {
	return len(g.Efforts) > 1
}

// splitModelEffort splits a model ID into its base ID and effort level if it ends
// with a recognized effort suffix like -low, -medium, -high, -xhigh.
// Returns baseID, effort (without leading dash), and whether a suffix was detected.
func splitModelEffort(id string) (string, string, bool) {
	lower := strings.ToLower(id)
	for _, suffix := range effortSuffixes {
		if strings.HasSuffix(lower, suffix) {
			base := id[:len(id)-len(suffix)]
			effort := strings.TrimPrefix(suffix, "-")
			return base, effort, true
		}
	}
	return id, "", false
}

// cleanDisplayName strips the effort suffix description from a display name if present.
// e.g. "Gemini 4 Argon (Medium)" -> "Gemini 4 Argon"
func cleanDisplayName(name string) string {
	lower := strings.ToLower(name)
	for _, suffix := range []string{"(low)", "(medium)", "(high)", "(xhigh)", "- low", "- medium", "- high", "- xhigh"} {
		if strings.HasSuffix(lower, suffix) {
			trimmed := strings.TrimSpace(name[:len(name)-len(suffix)])
			return trimmed
		}
	}
	return name
}

// groupModelEntries groups a flat slice of ModelCatalogEntry by base model ID
// when entries share the same base and differ only by effort suffixes (-low, -medium, -high, -xhigh).
// It preserves original ordering of the base models.
func groupModelEntries(entries []governance.ModelCatalogEntry) []GroupedModel {
	var result []GroupedModel
	indexMap := make(map[string]int)

	for _, entry := range entries {
		baseID, effort, hasEffort := splitModelEffort(entry.ID)
		if !hasEffort {
			// Check if already grouped (e.g. base model entry itself appeared)
			if idx, ok := indexMap[entry.ID]; ok {
				// Replace or update fallback entry if needed
				result[idx].Entry = entry
				continue
			}
			gm := GroupedModel{
				BaseID:      entry.ID,
				DisplayName: entry.DisplayName,
				Entry:       entry,
			}
			indexMap[entry.ID] = len(result)
			result = append(result, gm)
			continue
		}

		// It has an effort suffix
		if idx, ok := indexMap[baseID]; ok {
			result[idx].Efforts = append(result[idx].Efforts, EffortOption{
				Level: effort,
				Entry: entry,
			})
		} else {
			dispName := cleanDisplayName(entry.DisplayName)
			if dispName == "" {
				dispName = baseID
			}
			gm := GroupedModel{
				BaseID:      baseID,
				DisplayName: dispName,
				Entry:       entry,
				Efforts: []EffortOption{
					{
						Level: effort,
						Entry: entry,
					},
				},
			}
			indexMap[baseID] = len(result)
			result = append(result, gm)
		}
	}

	return result
}
