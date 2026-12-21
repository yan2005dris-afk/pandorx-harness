package project

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// SchemaInspection is the JSON schema identifier of an Inspection.
const SchemaInspection = "pandorx.repository_inspection/v1"

// Signal is one fact detected in a workspace, together with the evidence
// that produced it.
//
// The evidence is what makes a derived answer honest: a signal without
// evidence is an opinion, and an opinion is not a decision. The evidence
// string names the file and the fact, so a human can check the proposal
// without trusting the tool.
type Signal struct {
	// Name identifies the signal, for example "persistence.relational".
	Name string `json:"name"`

	// Evidence names the file and the fact, for example
	// "go.mod: go.etcd.io/bbolt v1.5.0".
	Evidence string `json:"evidence"`
}

// Inspection is the deterministic result of reading a workspace. It carries
// no conclusion of its own: it says what was found, and the application
// layer turns that into stage proposals.
type Inspection struct {
	// Schema is the JSON schema identifier.
	Schema string `json:"schema"`

	// Root is the workspace directory that was read.
	Root string `json:"root"`

	// Greenfield is true when the workspace holds no project manifest, so
	// there is nothing to derive any answer from.
	Greenfield bool `json:"greenfield"`

	// Signals are the detected facts, ordered by name and then by
	// evidence, so two reads of the same workspace produce the same
	// report.
	Signals []Signal `json:"signals"`

	// Dependencies are the raw dependency names extracted from project
	// manifests (go.mod, package.json, Cargo.toml, requirements.txt),
	// without signal vocabulary filtering. These complement Signals so
	// that technologies not matching a depRule still reach Context7 sync.
	Dependencies []string `json:"dependencies,omitempty"`

	// ReadAt is when the workspace was read.
	ReadAt time.Time `json:"read_at"`
}

// Validate reports whether the inspection is well formed.
func (i *Inspection) Validate() error {
	if i == nil {
		return fmt.Errorf("inspection: nil")
	}
	if i.Schema == "" {
		i.Schema = SchemaInspection
	}
	if i.Schema != SchemaInspection {
		return fmt.Errorf("inspection: unsupported schema %q", i.Schema)
	}
	if strings.TrimSpace(i.Root) == "" {
		return fmt.Errorf("inspection: root is required")
	}
	for _, s := range i.Signals {
		if strings.TrimSpace(s.Name) == "" {
			return fmt.Errorf("inspection: signal name is required")
		}
		if strings.TrimSpace(s.Evidence) == "" {
			return fmt.Errorf("inspection: signal %q must carry its evidence", s.Name)
		}
	}
	return nil
}

// Has reports whether a signal with the given name was detected.
func (i *Inspection) Has(name string) bool {
	if i == nil {
		return false
	}
	for _, s := range i.Signals {
		if s.Name == name {
			return true
		}
	}
	return false
}

// EvidenceFor returns the evidence of every signal with the given name, in
// the order the signals were detected.
func (i *Inspection) EvidenceFor(name string) []string {
	if i == nil {
		return nil
	}
	out := []string{}
	for _, s := range i.Signals {
		if s.Name == name {
			out = append(out, s.Evidence)
		}
	}
	return out
}

// Names returns the names of the detected signals, sorted and without
// duplicates.
func (i *Inspection) Names() []string {
	if i == nil {
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, s := range i.Signals {
		if !seen[s.Name] {
			seen[s.Name] = true
			out = append(out, s.Name)
		}
	}
	sort.Strings(out)
	return out
}

// StageProposal is a proposed answer for one onboarding stage, derived from
// the workspace.
//
// A proposal is not a decision. It is what the inspector believes the
// repository already says, offered to the human for confirmation. The
// evidence is what the human checks.
//
// Justification and Guardrails carry the KDD knowledge the inspector can
// derive from the workspace: the business "why" behind a stage decision and
// the inviolable constraints an AI agent must respect. They are optional:
// when the inspector cannot derive them, they stay empty and the human
// fills them during the interview.
type StageProposal struct {
	// Stage is the stage the proposal answers.
	Stage Stage `json:"stage"`

	// Option is the letter of the option of the ADR 0009 question, for
	// example "D".
	Option string `json:"option"`

	// Label is the option text of the ADR 0009 question, verbatim.
	Label string `json:"label"`

	// Evidence cites the repository facts the proposal rests on.
	Evidence []string `json:"evidence"`

	// Justification is the business "why" behind the proposal, derived from
	// workspace evidence.
	Justification string `json:"justification,omitempty"`

	// Guardrails are the inviolable constraints derived from workspace
	// evidence, one per line.
	Guardrails []string `json:"guardrails,omitempty"`
}

// Validate reports whether the proposal is well formed.
func (p *StageProposal) Validate() error {
	if p == nil {
		return fmt.Errorf("stage proposal: nil")
	}
	if p.Stage == "" {
		return fmt.Errorf("stage proposal: stage is required")
	}
	if strings.TrimSpace(p.Option) == "" {
		return fmt.Errorf("stage proposal: option is required")
	}
	if strings.TrimSpace(p.Label) == "" {
		return fmt.Errorf("stage proposal: label is required")
	}
	if len(p.Evidence) == 0 {
		return fmt.Errorf("stage proposal: a derived proposal must carry its evidence")
	}
	return nil
}
