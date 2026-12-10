package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// globalHome points the machine-scoped catalog at a temporary home.
func globalHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

func globalCatalogPath(home string) string {
	return filepath.Join(home, ".pandorx", "capabilities.db")
}

func writeCapabilityFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCapabilityGlobalScopeWritesToTheMachineCatalog(t *testing.T) {
	home := globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	file := writeCapabilityFile(t, work, "skill.yaml", "id: lint\nversion: 1.0.0\ndescription: Check code\n")

	out, err := executeCapability(t, "capability", "--global", "skill", "register", "--file", file)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if !strings.Contains(out, `"id": "lint"`) {
		t.Fatalf("register output = %s", out)
	}

	if _, err := os.Stat(globalCatalogPath(home)); err != nil {
		t.Fatalf("the global catalog was not created at %s: %v", globalCatalogPath(home), err)
	}
	if _, err := os.Stat(filepath.Join(work, ".pandorx", "pandorx.db")); !os.IsNotExist(err) {
		t.Fatalf("the global scope touched the workspace catalog")
	}

	out, err = executeCapability(t, "capability", "--global", "skill", "show", "lint")
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(out, `"description": "Check code"`) {
		t.Fatalf("show output = %s", out)
	}
}

func TestCapabilityGlobalScopeIsSeparateFromTheWorkspaceScope(t *testing.T) {
	home := globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	global := writeCapabilityFile(t, work, "global.yaml", "id: lint\nversion: 1.0.0\ndescription: Global lint\n")
	project := writeCapabilityFile(t, work, "project.yaml", "id: fmt\nversion: 1.0.0\ndescription: Project format\n")

	if _, err := executeCapability(t, "capability", "--global", "skill", "register", "--file", global); err != nil {
		t.Fatalf("register global: %v", err)
	}
	if _, err := executeCapability(t, "capability", "skill", "register", "--file", project); err != nil {
		t.Fatalf("register project: %v", err)
	}

	out, err := executeCapability(t, "capability", "--global", "skill", "list")
	if err != nil {
		t.Fatalf("list global: %v", err)
	}
	if !strings.Contains(out, `"lint"`) {
		t.Fatalf("the global listing does not hold the global skill: %s", out)
	}
	if strings.Contains(out, `"fmt"`) {
		t.Fatalf("the global listing holds a workspace skill: %s", out)
	}

	out, err = executeCapability(t, "capability", "skill", "list")
	if err != nil {
		t.Fatalf("list project: %v", err)
	}
	if !strings.Contains(out, `"fmt"`) {
		t.Fatalf("the workspace listing does not hold the workspace skill: %s", out)
	}
	if strings.Contains(out, `"lint"`) {
		t.Fatalf("the workspace listing holds a global skill: %s", out)
	}

	if _, err := os.Stat(globalCatalogPath(home)); err != nil {
		t.Fatalf("the global catalog is missing: %v", err)
	}
}

func TestCapabilityGlobalScopeRefusesTheDatabaseFlag(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	_, err := executeCapability(t, "capability", "--global", "--db", filepath.Join(work, "catalog.db"), "skill", "list")
	if err == nil {
		t.Fatal("expected an error when --db and --global are combined")
	}
	if !strings.Contains(err.Error(), "--global") || !strings.Contains(err.Error(), "--db") {
		t.Fatalf("the error does not name both flags: %v", err)
	}
}

func TestCapabilityGlobalScopeKeepsTheCatalogSelfConsistent(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	// A global role may only reference capabilities the global catalog holds.
	orphan := writeCapabilityFile(t, work, "orphan.yaml", "id: implementer\nversion: 1.0.0\nprovider: antigravity\nskill_ids:\n  - absent\n")
	_, err := executeCapability(t, "capability", "--global", "profile", "register", "--file", orphan)
	if err == nil {
		t.Fatal("expected the global catalog to refuse a role that references an absent capability")
	}
	if !strings.Contains(err.Error(), "absent") {
		t.Fatalf("the error does not name the absent capability: %v", err)
	}

	skill := writeCapabilityFile(t, work, "skill.yaml", "id: present\nversion: 1.0.0\ndescription: Present\n")
	if _, err := executeCapability(t, "capability", "--global", "skill", "register", "--file", skill); err != nil {
		t.Fatalf("register skill: %v", err)
	}
	role := writeCapabilityFile(t, work, "role.yaml", "id: implementer\nversion: 1.0.0\nprovider: antigravity\nskill_ids:\n  - present\n")
	if _, err := executeCapability(t, "capability", "--global", "profile", "register", "--file", role); err != nil {
		t.Fatalf("register role: %v", err)
	}
}

func TestCapabilityGlobalScopeUpdatesAndDeletes(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	initial := writeCapabilityFile(t, work, "initial.yaml", "id: lint\nversion: 1\ndescription: old\n")
	updated := writeCapabilityFile(t, work, "updated.yaml", "id: lint\nversion: 2\ndescription: new\n")

	if _, err := executeCapability(t, "capability", "--global", "skill", "register", "--file", initial); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := executeCapability(t, "capability", "--global", "skill", "update", "--file", updated); err != nil {
		t.Fatalf("update: %v", err)
	}
	out, err := executeCapability(t, "capability", "--global", "skill", "show", "lint")
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(out, `"version": "2"`) {
		t.Fatalf("show output = %s", out)
	}

	if _, err := executeCapability(t, "capability", "--global", "skill", "delete", "lint"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := executeCapability(t, "capability", "--global", "skill", "show", "lint"); err == nil {
		t.Fatal("expected the deleted capability to be absent from the global catalog")
	}
}
