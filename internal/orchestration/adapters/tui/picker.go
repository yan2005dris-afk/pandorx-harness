package tui

import "strings"

// Picker is a list of options with a cursor.
//
// The menu, the models of the roles and the decision about the delegation are
// the same thing with different content: a list the person chooses one entry
// of.
type Picker struct {
	// Options are the entries of the list.
	Options []string

	// Cursor is the index of the entry under the cursor.
	Cursor int
}

// Move moves the cursor by delta, and stops at the ends.
func (p *Picker) Move(delta int) {
	if len(p.Options) == 0 {
		return
	}
	p.Cursor += delta
	if p.Cursor < 0 {
		p.Cursor = 0
	}
	if p.Cursor >= len(p.Options) {
		p.Cursor = len(p.Options) - 1
	}
}

// Selected returns the option under the cursor.
func (p Picker) Selected() string {
	if p.Cursor < 0 || p.Cursor >= len(p.Options) {
		return ""
	}
	return p.Options[p.Cursor]
}

// View renders the list, with the cursor on the entry it is on.
func (p Picker) View() string {
	lines := make([]string, 0, len(p.Options))
	for i, option := range p.Options {
		marker := "  "
		if i == p.Cursor {
			marker = "> "
		}
		lines = append(lines, body(marker+option))
	}
	return strings.Join(lines, "\n")
}
