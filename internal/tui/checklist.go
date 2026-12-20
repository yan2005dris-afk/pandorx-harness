package tui

// Checklist is the list of capabilities the person chooses some of.
//
// The MCP servers and the skills are the same thing with different content: a
// list the person marks with the space bar, and the ones that are not marked
// are not installed. The recommended ones start marked, because the person
// deselects what she does not want and not the other way around.
type Checklist struct {
	// IDs are the identifiers of the capabilities, in the order they are
	// shown.
	IDs []string

	// Selected are the identifiers of the capabilities the person chose.
	Selected map[string]bool

	// Cursor is the index of the capability under the cursor.
	Cursor int
}

// newChecklist builds the list of the capabilities, with the recommended ones
// chosen.
//
// The recommended ones start chosen because they are the ones pandorx
// believes in: a checklist that starts empty asks the person to do the work
// of the catalog.
func newChecklist(ids []string, recommended map[string]bool) Checklist {
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = recommended[id]
	}
	return Checklist{IDs: ids, Selected: selected}
}

// toggle turns the capability under the cursor on or off.
func (c *Checklist) toggle() {
	if c.Cursor < 0 || c.Cursor >= len(c.IDs) {
		return
	}
	id := c.IDs[c.Cursor]
	if c.Selected == nil {
		c.Selected = map[string]bool{}
	}
	c.Selected[id] = !c.Selected[id]
}

// moveCursor walks the list of the capabilities.
func (c *Checklist) moveCursor(delta int) {
	if len(c.IDs) == 0 {
		c.Cursor = 0
		return
	}
	c.Cursor += delta
	if c.Cursor < 0 {
		c.Cursor = 0
	}
	if c.Cursor >= len(c.IDs) {
		c.Cursor = len(c.IDs) - 1
	}
}

// chosen returns the identifiers of the capabilities the person chose, in the
// order of the list.
//
// The order is the order of the screen: the installer writes the home of the
// agents in the order the person saw.
func (c Checklist) chosen() []string {
	out := []string{}
	for _, id := range c.IDs {
		if c.Selected[id] {
			out = append(out, id)
		}
	}
	return out
}

// capabilityLine renders the entry of a capability: the box that chooses it,
// its identifier, and the mark of the ones pandorx recommends.
func capabilityLine(id string, recommended, selected bool) string {
	box := "[ ]"
	if selected {
		box = "[x]"
	}
	line := box + " " + id
	if recommended {
		line += "  recomendado"
	}
	return body(line)
}
