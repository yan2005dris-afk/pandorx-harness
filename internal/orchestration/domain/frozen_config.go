package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// FrozenConfig is the resolved dispatch configuration captured with the
// frozen task and persisted in the lineage payload, so a dispatch never
// re-derives it from a mutable ticket (ADR 0040 D2). No column, no DDL.
type FrozenConfig struct {
	Role                  string                  `json:"role"`
	Provider              string                  `json:"provider"`
	Model                 string                  `json:"model"`
	Skills                []string                `json:"skills,omitempty"`
	RequiredCapabilities  []string                `json:"required_capabilities,omitempty"`
	BudgetLines           int                     `json:"budget_lines,omitempty"`
	ExecutionTimeoutMS    int64                   `json:"execution_timeout_ms,omitempty"`
	ExecutionBudget       sdomain.ExecutionBudget `json:"execution_budget,omitempty"`
	Lenses                []string                `json:"lenses,omitempty"`
	BaseBranch            string                  `json:"base_branch,omitempty"`
	PDDGatePolicy         *PDDGatePolicy          `json:"pdd_gate_policy,omitempty"`
	RequireReviewApproval bool                    `json:"require_review_approval"`
}

// FrozenConfigHashVersion identifies the canonical configuration encoding.
// Changing the fields or their meaning must bump it. v2 adds the execution
// budget fingerprint (ADR 0046 D1).
const FrozenConfigHashVersion = "pandorx.delegation.config/v2"

// Hash returns the versioned SHA-256 of the canonical configuration. Two
// dispatches are equivalent exactly when their hashes match; the order of the
// listed skills, capabilities and lenses is preserved because it can change
// what runs.
func (c FrozenConfig) Hash() (string, error) {
	payload, err := json.Marshal([]any{
		FrozenConfigHashVersion, strings.TrimSpace(c.Role), strings.TrimSpace(c.Provider), strings.TrimSpace(c.Model),
		nonEmptyStrings(c.Skills), nonEmptyStrings(c.RequiredCapabilities), c.BudgetLines, c.ExecutionTimeoutMS,
		c.ExecutionBudget.Fingerprint(),
		nonEmptyStrings(c.Lenses), strings.TrimSpace(c.BaseBranch), c.PDDGatePolicy, c.RequireReviewApproval,
	})
	if err != nil {
		return "", fmt.Errorf("frozen config: encode fingerprint: %w", err)
	}
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func nonEmptyStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
