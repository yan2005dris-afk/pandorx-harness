package delegate_jobs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// requestFingerprintVersion identifies the canonical encoding. Any change to
// the fields or their meaning must bump it.
const requestFingerprintVersion = "pandorx.delegation.request/v7"

// requestFingerprint is the canonical form of a delegation request. It is a
// struct, not a map, so encoding/json always serializes the fields in this
// exact order with unambiguous escaping.
//
// Skills preserve their order: the injected list can change the prompt, so two
// requests that differ only in skill order are not assumed equivalent.
type requestFingerprint struct {
	Version               string   `json:"version"`
	Role                  string   `json:"role"`
	Provider              string   `json:"provider"`
	Model                 string   `json:"model"`
	Task                  string   `json:"task"`
	Phase                 string   `json:"phase"`
	TicketID              string   `json:"ticket_id"`
	GroupID               string   `json:"group_id"`
	BaseBranch            string   `json:"base_branch"`
	Resume                bool     `json:"resume"`
	Skills                []string `json:"skills"`
	RequireReviewApproval bool     `json:"require_review_approval"`
	MaxAttempts           int      `json:"max_attempts"`
	Priority              int      `json:"priority"`
	RequiredCapabilities  []string `json:"required_capabilities"`
	BudgetLines           int      `json:"budget_lines"`
	ExecutionTimeoutMS    int64    `json:"execution_timeout_ms"`
	ExecutionBudget       string   `json:"execution_budget"`
}

// RequestHash returns the SHA-256 of the canonical encoding of the effective
// request configuration. Two requests are equivalent exactly when their hashes
// match. It never includes lifecycle fields (state, lease, timestamps) or the
// idempotency key.
func RequestHash(job *project.DelegateJob) (string, error) {
	if job == nil {
		return "", errors.New("delegate_jobs: job is nil")
	}
	skills := make([]string, 0, len(job.Skills))
	for _, skill := range job.Skills {
		if trimmed := strings.TrimSpace(skill); trimmed != "" {
			skills = append(skills, trimmed)
		}
	}
	capabilities := make([]string, 0, len(job.RequiredCapabilities))
	for _, capability := range job.RequiredCapabilities {
		if trimmed := strings.TrimSpace(capability); trimmed != "" {
			capabilities = append(capabilities, trimmed)
		}
	}
	payload, err := json.Marshal(requestFingerprint{
		Version:               requestFingerprintVersion,
		Role:                  job.Role,
		Provider:              job.Provider,
		Model:                 job.Model,
		Task:                  job.Task,
		Phase:                 job.Phase,
		TicketID:              job.TicketID,
		GroupID:               job.GroupID,
		BaseBranch:            job.BaseBranch,
		Resume:                job.Resume,
		Skills:                skills,
		RequireReviewApproval: job.ReviewApprovalRequired(),
		MaxAttempts:           job.MaxAttempts,
		Priority:              job.Priority,
		RequiredCapabilities:  capabilities,
		BudgetLines:           job.BudgetLines,
		ExecutionTimeoutMS:    job.ExecutionTimeoutMS,
		ExecutionBudget:       job.ExecutionBudget().Fingerprint(),
	})
	if err != nil {
		return "", fmt.Errorf("delegate_jobs: encode request fingerprint: %w", err)
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}
