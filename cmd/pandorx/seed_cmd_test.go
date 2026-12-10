package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCapabilityProfileSeedInstallsTheShippedRoles covers the seed of the role
// catalog: the roles pandorx ships are installed in the selected scope.
func TestCapabilityProfileSeedInstallsTheShippedRoles(t *testing.T) {
	home := globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	out, err := executeCapability(t, "capability", "--global", "profile", "seed")
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	for _, id := range []string{"orchestrator", "implementer", "reviewer"} {
		if !strings.Contains(out, `"`+id+`"`) {
			t.Errorf("the seed output does not name %q: %s", id, out)
		}
	}
	if _, err := os.Stat(globalCatalogPath(home)); err != nil {
		t.Fatalf("the global catalog was not created: %v", err)
	}

	out, err = executeCapability(t, "capability", "--global", "profile", "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, id := range []string{"orchestrator", "implementer", "reviewer"} {
		if !strings.Contains(out, `"id": "`+id+`"`) {
			t.Errorf("the global catalog does not hold %q: %s", id, out)
		}
	}

	// The seed is idempotent: a second run installs nothing.
	out, err = executeCapability(t, "capability", "--global", "profile", "seed")
	if err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if !strings.Contains(out, `"seeded": []`) {
		t.Errorf("the second seed installed something: %s", out)
	}
}

// TestCapabilityProfileSeedLeavesACuratedRoleAlone covers the rule that makes
// the seed safe: the catalog is curated, and a seed never replaces a role a
// person edited.
func TestCapabilityProfileSeedLeavesACuratedRoleAlone(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	curated := filepath.Join(work, "curated.yaml")
	content := "id: implementer\nversion: 2.0.0\ndescription: The model this machine wants\nprovider: antigravity\nmodel: gemini-2.5-pro\n"
	if err := os.WriteFile(curated, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := executeCapability(t, "capability", "--global", "profile", "register", "--file", curated); err != nil {
		t.Fatalf("register: %v", err)
	}

	out, err := executeCapability(t, "capability", "--global", "profile", "seed")
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if !strings.Contains(out, `"skipped": [`) || !strings.Contains(out, `"implementer"`) {
		t.Errorf("the seed did not report the curated role as skipped: %s", out)
	}

	out, err = executeCapability(t, "capability", "--global", "profile", "show", "implementer")
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(out, `"model": "gemini-2.5-pro"`) {
		t.Errorf("the curated role was replaced: %s", out)
	}
	if !strings.Contains(out, `"version": "2.0.0"`) {
		t.Errorf("the curated role was replaced: %s", out)
	}
}
