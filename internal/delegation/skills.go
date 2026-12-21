package delegation

import (
	"context"
	"fmt"
	"sort"
)

// SkillSummary is the lightweight description of a skill for lazy discovery.
type SkillSummary struct {
	ID          string `json:"id" jsonschema:"the identifier of the skill"`
	Description string `json:"description,omitempty" jsonschema:"a short summary of what the skill does and when to use it"`
}

// ListAvailableSkillsOutput is the answer of the list_available_skills tool.
type ListAvailableSkillsOutput struct {
	Skills []SkillSummary `json:"skills" jsonschema:"the available skills in the catalog"`
}

// ListAvailableSkills reads the catalog and returns the light skill summaries.
func ListAvailableSkills(ctx context.Context, cfg *DelegationConfig) (ListAvailableSkillsOutput, error) {
	if cfg.Catalog == nil {
		return ListAvailableSkillsOutput{Skills: []SkillSummary{}}, nil
	}
	skills, err := cfg.Catalog.ListSkills(ctx)
	if err != nil {
		return ListAvailableSkillsOutput{}, fmt.Errorf("mcp server: list skills: %w", err)
	}

	summaries := make([]SkillSummary, 0, len(skills))
	for _, sk := range skills {
		summaries = append(summaries, SkillSummary{
			ID:          sk.ID,
			Description: sk.Description,
		})
	}

	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].ID < summaries[j].ID
	})

	return ListAvailableSkillsOutput{Skills: summaries}, nil
}
