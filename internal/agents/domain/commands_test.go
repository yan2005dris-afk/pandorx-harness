package domain_test

import (
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

func TestDefaultSlashCommands(t *testing.T) {
	cmds := agents.DefaultSlashCommands()
	if len(cmds) != 4 {
		t.Fatalf("expected 4 canonical slash commands, got %d", len(cmds))
	}

	expected := map[string]struct {
		name       string
		invocation string
	}{
		"status":   {"pandorx:status", "pandorx status"},
		"delegate": {"pandorx:delegate", "pandorx delegate"},
		"lineage":  {"pandorx:lineage", "pandorx lineage"},
		"init":     {"pandorx:init", "pandorx init"},
	}

	for _, cmd := range cmds {
		exp, ok := expected[cmd.ID]
		if !ok {
			t.Errorf("unexpected command ID %q", cmd.ID)
			continue
		}
		if cmd.Name != exp.name {
			t.Errorf("command %s name = %q, want %q", cmd.ID, cmd.Name, exp.name)
		}
		if cmd.Invocation != exp.invocation {
			t.Errorf("command %s invocation = %q, want %q", cmd.ID, cmd.Invocation, exp.invocation)
		}
		if cmd.Description == "" {
			t.Errorf("command %s description is empty", cmd.ID)
		}
	}
}
