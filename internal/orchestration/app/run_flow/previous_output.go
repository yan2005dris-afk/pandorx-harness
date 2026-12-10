package run_flow

import (
	"fmt"
	"strings"
)

// PreviousOutputRef is the reference to the output of the previous step.
//
// The prompt carries directions, never the content. An agent that needs the
// previous output reads it from the store, and three things follow: the
// context of a step stops growing with the size of the plan, the plan stays
// in the store versioned and auditable instead of dissolved in a prompt, and
// a second agent can read the same artifact without the first one passing it.
//
// The reference carries what to read, where it is, and how to get there. A
// reference without a direction sends the implementer looking for nothing.
type PreviousOutputRef struct {
	// StepID is the identifier of the step whose output is referenced.
	StepID string
	// LineageID is the lineage that holds the step.
	LineageID string
	// StorePath is the file that holds the lineage, when the caller knows it.
	StorePath string
}

// Render returns the directions to read the referenced output.
//
// A reference without a step says nothing: there is no previous step to point
// at, and an empty direction would send the agent looking for a step that
// does not exist.
func (p PreviousOutputRef) Render() string {
	if p.StepID == "" {
		return ""
	}
	lines := []string{
		"The output of the previous step is in the store, not in this prompt.",
		"",
		fmt.Sprintf("  what:  the output of step %s", p.StepID),
		fmt.Sprintf("  where: the lineage %s", p.LineageID),
	}
	if p.StorePath != "" {
		lines = append(lines, fmt.Sprintf("         in %s", p.StorePath))
	}
	// The command names the store when it is known, so the reference is
	// runnable as it stands.
	command := fmt.Sprintf("pandorx lineage show %s --output %s", p.LineageID, p.StepID)
	if p.StorePath != "" {
		command += " --db " + p.StorePath
	}
	lines = append(lines, "  how:   "+command)
	return strings.Join(lines, "\n")
}
