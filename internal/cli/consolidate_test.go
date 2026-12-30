package cli

import (
	"strings"
	"testing"
)

// TestConsolidatedCommandGroups: the new homes exist and show in the help;
// the old names keep working as hidden aliases that point at the new home.
func TestConsolidatedCommandGroups(t *testing.T) {
	root := NewRootCmd()
	newHomes := [][]string{
		{"knowledge", "search"}, {"knowledge", "remember"}, {"knowledge", "sync"},
		{"memory", "search"}, {"memory", "remember"}, {"memory", "relate"}, {"memory", "related"},
		{"pdd", "scaffold"}, {"pdd", "validate", "plan"}, {"pdd", "validate", "review"},
		{"pdd", "search", "tasks"}, {"pdd", "search", "specs"},
		{"review", "rerun"}, {"code", "complexity"},
		{"capability", "profile", "effective"}, {"capability", "skill", "effective"},
		{"hooks", "install"}, {"sync", "apply"},
	}
	for _, path := range newHomes {
		c, _, err := root.Find(path)
		if err != nil || c.Name() != path[len(path)-1] {
			t.Errorf("pandorx %s: not found (%v)", strings.Join(path, " "), err)
			continue
		}
		if c.Hidden {
			t.Errorf("pandorx %s must show in the help", strings.Join(path, " "))
		}
	}
	aliases := map[string]string{
		"search-knowledge": "pandorx knowledge search", "remember-knowledge": "pandorx knowledge remember",
		"sync-docs": "pandorx knowledge sync", "remember-project": "pandorx memory remember",
		"create-relation": "pandorx memory relate", "get-related-records": "pandorx memory related",
		"list-roles": "pandorx capability profile effective", "list-skills": "pandorx capability skill effective",
		"plan scaffold": "pandorx pdd scaffold", "plan validate": "pandorx pdd validate plan",
		"review validate": "pandorx pdd validate review", "review complexity": "pandorx code complexity",
		"search tasks": "pandorx pdd search tasks", "search specs": "pandorx pdd search specs",
		"lineage review": "pandorx review rerun",
		"install-hooks":  "pandorx hooks install", "apply": "pandorx sync apply",
	}
	for old, replacement := range aliases {
		path := strings.Fields(old)
		c, _, err := root.Find(path)
		if err != nil || c.Name() != path[len(path)-1] {
			t.Errorf("old `pandorx %s` must keep working: %v", old, err)
			continue
		}
		if !c.Hidden || c.Annotations["deprecated-alias-of"] != replacement {
			t.Errorf("`pandorx %s`: hidden=%t alias-of=%q, want hidden alias of %q", old, c.Hidden, c.Annotations["deprecated-alias-of"], replacement)
		}
	}
	for _, gone := range []string{"reindex-knowledge"} {
		if c, _, err := root.Find([]string{gone}); err == nil && c != root {
			t.Errorf("`pandorx %s` does nothing and must be removed", gone)
		}
	}
	for _, group := range []string{"plan", "search", "hook-guard", "trace", "test"} {
		if c, _, _ := root.Find([]string{group}); c == nil || !c.Hidden {
			t.Errorf("the internal/old `%s` command must be hidden", group)
		}
	}
}
