package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// ChildBatchResultsSchema versions the sealed ledger payload of a child batch.
const ChildBatchResultsSchema = "pandorx.child_batch_results/v1"

const (
	maxChildBatchUnits        = 256    // bounds one ledger payload
	maxChildBatchOutputRunes  = 2048   // bounds one unit output
	maxChildBatchResultsBytes = 512000 // bounds a payload before parsing
)

// ChildBatchMode is the typed origin of a child batch.
type ChildBatchMode string

const (
	ChildBatchModePandorx ChildBatchMode = "pandorx"
	ChildBatchModeNative  ChildBatchMode = "native"
)

func (m ChildBatchMode) Valid() bool {
	return m == ChildBatchModePandorx || m == ChildBatchModeNative
}

// ChildBatchOutcome is the disposition sealed with a batch's results.
type ChildBatchOutcome string

const (
	ChildBatchOutcomeCompleted ChildBatchOutcome = "completed"
	ChildBatchOutcomeRejected  ChildBatchOutcome = "rejected"
	ChildBatchOutcomeCancelled ChildBatchOutcome = "cancelled"
	ChildBatchOutcomeHostOwned ChildBatchOutcome = "host_owned"
	ChildBatchOutcomeAbandoned ChildBatchOutcome = "abandoned"
)

func (o ChildBatchOutcome) Valid() bool {
	switch o {
	case ChildBatchOutcomeCompleted, ChildBatchOutcomeRejected, ChildBatchOutcomeCancelled,
		ChildBatchOutcomeHostOwned, ChildBatchOutcomeAbandoned:
		return true
	}
	return false
}

// ChildBatchUnit is one sealed unit: a Job externally or a host agent natively.
type ChildBatchUnit struct {
	Ticket    string         `json:"ticket"`
	Role      string         `json:"role"`
	Mode      ChildBatchMode `json:"mode"`
	JobID     string         `json:"job_id,omitempty"`
	LineageID string         `json:"lineage_id,omitempty"`
	State     string         `json:"state,omitempty"`
	Output    string         `json:"output,omitempty"`
	AgentID   string         `json:"agent_id,omitempty"`
}

// ChildBatchResults is the sealed, bounded and sanitized outcome of a batch.
type ChildBatchResults struct {
	Schema  string            `json:"schema"`
	Outcome ChildBatchOutcome `json:"outcome"`
	Units   []ChildBatchUnit  `json:"units"`
}

// ChildBatch is the durable ledger row of one batch.
type ChildBatch struct {
	BatchID     string
	ParentJobID string
	Decision    string
	Mode        ChildBatchMode
	Results     *ChildBatchResults
}

// Validate rejects a payload that is not v1, not bounded, or repeats a ticket.
func (r ChildBatchResults) Validate() error {
	if r.Schema != ChildBatchResultsSchema {
		return fmt.Errorf("child batch results: schema %q is not %s", r.Schema, ChildBatchResultsSchema)
	}
	if !r.Outcome.Valid() {
		return fmt.Errorf("child batch results: outcome %q is not a known disposition", r.Outcome)
	}
	if len(r.Units) > maxChildBatchUnits {
		return fmt.Errorf("child batch results: %d units exceed the %d bound", len(r.Units), maxChildBatchUnits)
	}
	seen := make(map[string]bool, len(r.Units))
	for index, unit := range r.Units {
		ticket := strings.TrimSpace(unit.Ticket)
		if ticket == "" {
			return fmt.Errorf("child batch results: unit %d has no ticket", index)
		}
		if seen[ticket] {
			return fmt.Errorf("child batch results: ticket %q appears more than once", ticket)
		}
		seen[ticket] = true
		if strings.TrimSpace(unit.Role) == "" {
			return fmt.Errorf("child batch results: unit %q has no role", ticket)
		}
		if !unit.Mode.Valid() {
			return fmt.Errorf("child batch results: unit %q has mode %q", ticket, unit.Mode)
		}
		if unit.Mode == ChildBatchModePandorx && strings.TrimSpace(unit.JobID) == "" {
			return fmt.Errorf("child batch results: external unit %q has no job id", ticket)
		}
		if unit.Mode == ChildBatchModeNative && strings.TrimSpace(unit.AgentID) == "" {
			return fmt.Errorf("child batch results: native unit %q has no agent id", ticket)
		}
		if strings.TrimSpace(unit.State) == "" {
			return fmt.Errorf("child batch results: unit %q has no state", ticket)
		}
		if utf8.RuneCountInString(unit.Output) > maxChildBatchOutputRunes {
			return fmt.Errorf("child batch results: unit %q output exceeds %d runes", ticket, maxChildBatchOutputRunes)
		}
	}
	return nil
}

// Marshal bounds, validates and encodes the payload.
func (r ChildBatchResults) Marshal() ([]byte, error) {
	normalized := r
	normalized.Units = make([]ChildBatchUnit, len(r.Units))
	for index, unit := range r.Units {
		unit.Ticket, unit.Role = strings.TrimSpace(unit.Ticket), strings.TrimSpace(unit.Role)
		unit.JobID, unit.LineageID = strings.TrimSpace(unit.JobID), strings.TrimSpace(unit.LineageID)
		unit.State, unit.AgentID = strings.TrimSpace(unit.State), strings.TrimSpace(unit.AgentID)
		unit.Output = boundChildBatchText(unit.Output, maxChildBatchOutputRunes)
		normalized.Units[index] = unit
	}
	if err := normalized.Validate(); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("child batch results: encode: %w", err)
	}
	if len(payload) > maxChildBatchResultsBytes {
		return nil, fmt.Errorf("child batch results: encoded payload of %d bytes exceeds %d", len(payload), maxChildBatchResultsBytes)
	}
	return payload, nil
}

// UnmarshalChildBatchResults parses a bounded payload strictly as v1.
func UnmarshalChildBatchResults(raw []byte) (ChildBatchResults, error) {
	if len(raw) > maxChildBatchResultsBytes {
		return ChildBatchResults{}, fmt.Errorf("child batch results: payload of %d bytes exceeds %d", len(raw), maxChildBatchResultsBytes)
	}
	var results ChildBatchResults
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&results); err != nil {
		return ChildBatchResults{}, fmt.Errorf("child batch results: decode: %w", err)
	}
	if err := results.Validate(); err != nil {
		return ChildBatchResults{}, err
	}
	return results, nil
}

// boundChildBatchText makes text valid UTF-8, drops NULs, and bounds it by runes.
func boundChildBatchText(text string, max int) string {
	text = strings.ReplaceAll(strings.ToValidUTF8(text, "\uFFFD"), "\x00", "")
	if max <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	if max == 1 {
		return string(runes[:1])
	}
	return string(runes[:max-1]) + "…"
}
