package domain

import (
	"fmt"
	"strings"
)

// WorkTestGroup is a group of tests: the kind of test and what it covers.
type WorkTestGroup struct {
	// Kind names the kind of test: unitarias, integracion, e2e, or whatever
	// the project calls them.
	Kind string `json:"kind" yaml:"kind"`

	// Items are the cases of the group.
	Items []string `json:"items,omitempty" yaml:"items,omitempty"`
}

// WorkSpec is the specification of a unit of work: what it is about, what it
// has to do, and how anyone can tell that it is done.
//
// The acceptance criteria are the part that travels. An agent that receives
// the work can tell when it is finished without asking, and a reviewer has
// something to check the result against. That is what makes a ticket
// delegable: the contract says what goes in and what comes out, and the
// criteria say when it is done.
type WorkSpec struct {
	// Context is what the work is about.
	Context string `json:"context,omitempty" yaml:"context,omitempty"`

	// Objective is what the work achieves.
	Objective string `json:"objective,omitempty" yaml:"objective,omitempty"`

	// Requirements are what the work has to do.
	Requirements []string `json:"requirements,omitempty" yaml:"requirements,omitempty"`

	// Acceptance are the criteria that tell the work is done.
	Acceptance []string `json:"acceptance,omitempty" yaml:"acceptance,omitempty"`

	// Technical are the technical considerations the work has to respect.
	Technical []string `json:"technical,omitempty" yaml:"technical,omitempty"`

	// Tests are the tests the work has to come with, by kind.
	Tests []WorkTestGroup `json:"tests,omitempty" yaml:"tests,omitempty"`

	// References are the artifacts the work rests on.
	References []string `json:"references,omitempty" yaml:"references,omitempty"`

	// Deliverables are what the work hands over.
	Deliverables []string `json:"deliverables,omitempty" yaml:"deliverables,omitempty"`
}

// Validate reports whether the specification is well formed.
func (s WorkSpec) Validate() error {
	if strings.TrimSpace(s.Context) != s.Context {
		return fmt.Errorf("work spec: the context has surrounding whitespace")
	}
	if strings.TrimSpace(s.Objective) != s.Objective {
		return fmt.Errorf("work spec: the objective has surrounding whitespace")
	}
	for _, group := range s.Tests {
		if strings.TrimSpace(group.Kind) == "" {
			return fmt.Errorf("work spec: a group of tests has no kind")
		}
	}
	return nil
}

// IsEmpty reports whether the specification says nothing.
func (s WorkSpec) IsEmpty() bool {
	return strings.TrimSpace(s.Context) == "" &&
		strings.TrimSpace(s.Objective) == "" &&
		len(s.Requirements) == 0 &&
		len(s.Acceptance) == 0 &&
		len(s.Technical) == 0 &&
		len(s.Tests) == 0 &&
		len(s.References) == 0 &&
		len(s.Deliverables) == 0
}
