package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func findCmd(t *testing.T, root *cobra.Command, path ...string) *cobra.Command {
	t.Helper()
	c, _, err := root.Find(path)
	if err != nil || c == nil || c.Name() != path[len(path)-1] {
		t.Fatalf("command %v not found: %v", path, err)
	}
	return c
}

func TestOldStatusCommandsAreHiddenAliases(t *testing.T) {
	jobs := newJobCmd()
	for _, name := range []string{"status", "watch"} {
		c := findCmd(t, jobs, name)
		if !c.Hidden || !strings.Contains(c.Annotations["deprecated-alias-of"], "pandorx status") {
			t.Fatalf("job %s: hidden=%t alias-of=%q, want a hidden alias of pandorx status", name, c.Hidden, c.Annotations["deprecated-alias-of"])
		}
	}
	if c := findCmd(t, jobs, "wait"); c.Hidden {
		t.Fatal("job wait stays: it is the reactive wait pattern")
	}
	project := newProjectCmd()
	if c := findCmd(t, project, "status"); !c.Hidden || c.Annotations["deprecated-alias-of"] == "" {
		t.Fatal("project status must be a deprecated alias")
	}
	if !project.Hidden {
		t.Fatal("the project group only held status: hide it")
	}
	statusCmd := findCmd(t, newDelegationCmd(), "status")
	if f := statusCmd.Flags().Lookup("job"); f == nil || !f.Hidden {
		t.Fatal("delegation status --job must be a deprecated flag")
	}
}
