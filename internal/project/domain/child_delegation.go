package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// ChildDelegationPrefix identifies a structured proposal in a job's input question.
const ChildDelegationPrefix = "PANDORX_CHILD_DELEGATION "

type ChildDelegationUnit struct {
	Role   string `json:"role"`
	Ticket string `json:"ticket"`
	Task   string `json:"task,omitempty"`
}

type ChildDelegationProposal struct {
	Mode  string                `json:"mode"`
	Units []ChildDelegationUnit `json:"units"`
}

// ChildProposal returns the proposal and its checkpoint-specific identifier.
func (j *DelegateJob) ChildProposal() (ChildDelegationProposal, string, error) {
	raw, ok := strings.CutPrefix(j.Question, ChildDelegationPrefix)
	var proposal ChildDelegationProposal
	if !ok || j.Role != "orchestrator" || j.Phase == "planning" || j.StepID == "" {
		return proposal, "", fmt.Errorf("job %q has no child delegation proposal", j.ID)
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&proposal); err != nil {
		return proposal, "", fmt.Errorf("decode child delegation proposal: %w", err)
	}
	if !json.Valid([]byte(raw)) || (proposal.Mode != "pandorx" && proposal.Mode != "native") || len(proposal.Units) == 0 {
		return proposal, "", fmt.Errorf("child proposal requires an execution mode and at least one unit")
	}
	seen := make(map[string]bool)
	for _, unit := range proposal.Units {
		if (unit.Role != "implementer" && unit.Role != "planner" && !(unit.Role == "reviewer" && proposal.Mode == "native")) ||
			unit.Ticket == "" || strings.ContainsAny(unit.Ticket, "/\\") || unit.Ticket == "." || unit.Ticket == ".." || seen[unit.Ticket] {
			return proposal, "", fmt.Errorf("invalid or repeated child unit %q for role %q", unit.Ticket, unit.Role)
		}
		seen[unit.Ticket] = true
	}
	sum := sha256.Sum256([]byte(j.ID + "\x00" + j.StepID + "\x00" + raw))
	return proposal, "child-" + hex.EncodeToString(sum[:]), nil
}
