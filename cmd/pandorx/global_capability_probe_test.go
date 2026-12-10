package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// probeHome points the machine-scoped catalog at a temporary home and returns it.
func probeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

// probeFile writes a capability definition in a temporary directory.
func probeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestProbeGlobalScopeWritesOnlyTheMachineCatalog covers S1: the global scope
// writes to the home-scoped catalog and to nothing else.
func TestProbeGlobalScopeWritesOnlyTheMachineCatalog(t *testing.T) {
	home := probeHome(t)
	work := t.TempDir()
	t.Chdir(work)

	file := probeFile(t, work, "skill.yaml", "id: lint\nversion: 1.0.0\ndescription: Check code\n")
	if _, err := executeCapability(t, "capability", "--global", "skill", "register", "--file", file); err != nil {
		t.Fatalf("register: %v", err)
	}

	if _, err := os.Stat(filepath.Join(home, ".pandorx", "capabilities.db")); err != nil {
		t.Fatalf("the global catalog is missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, ".pandorx", "pandorx.db")); !os.IsNotExist(err) {
		t.Fatal("the global scope touched the workspace catalog")
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != ".pandorx" {
		t.Fatalf("the global scope created %v in the home, want only .pandorx", entries)
	}
}

// TestProbeGlobalCatalogIsPrivateAndHoldsOnlyCapabilities covers S1: the
// machine catalog is private and holds only the capability buckets.
func TestProbeGlobalCatalogIsPrivateAndHoldsOnlyCapabilities(t *testing.T) {
	home := probeHome(t)
	work := t.TempDir()
	t.Chdir(work)

	file := probeFile(t, work, "skill.yaml", "id: lint\nversion: 1.0.0\ndescription: Check code\n")
	if _, err := executeCapability(t, "capability", "--global", "skill", "register", "--file", file); err != nil {
		t.Fatalf("register: %v", err)
	}

	dirInfo, err := os.Stat(filepath.Join(home, ".pandorx"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Errorf("the home catalog directory mode = %o, want 700", perm)
	}
	fileInfo, err := os.Stat(filepath.Join(home, ".pandorx", "capabilities.db"))
	if err != nil {
		t.Fatal(err)
	}
	if fileInfo.Size() == 0 {
		t.Errorf("the global catalog file is empty")
	}

	db, err := platsqlite.Open(filepath.Join(home, ".pandorx", "capabilities.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM capabilities WHERE kind = 'skill' AND id = 'lint';").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("the global catalog skill count = %d, want 1", count)
	}
}

// TestProbeGlobalAndDatabaseFlagsAreRefused covers S1: the path of the machine
// catalog is not configurable, and a refused command creates nothing.
func TestProbeGlobalAndDatabaseFlagsAreRefused(t *testing.T) {
	home := probeHome(t)
	work := t.TempDir()
	t.Chdir(work)

	db := filepath.Join(work, "catalog.db")
	if _, err := executeCapability(t, "capability", "--global", "--db", db, "skill", "list"); err == nil ||
		!strings.Contains(err.Error(), "--global") || !strings.Contains(err.Error(), "--db") {
		t.Fatalf("expected the refusal of --global with --db, got %v", err)
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatal("the refused command created the --db path")
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the refused command created %v in the home", entries)
	}
}

// TestProbeTheGlobalScopeNamesItsFile covers S1: the command says out loud
// which file it writes.
func TestProbeTheGlobalScopeNamesItsFile(t *testing.T) {
	home := probeHome(t)
	work := t.TempDir()
	t.Chdir(work)

	file := probeFile(t, work, "skill.yaml", "id: lint\nversion: 1.0.0\ndescription: Check code\n")
	want := filepath.Join(home, ".pandorx", "capabilities.db")

	out, err := executeCapability(t, "capability", "--global", "skill", "register", "--file", file)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if !strings.Contains(out, want) {
		t.Errorf("the write output does not name %s: %s", want, out)
	}
	out, err = executeCapability(t, "capability", "--global", "skill", "show", "lint")
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(out, want) {
		t.Errorf("the read output does not name %s: %s", want, out)
	}
}

// TestProbeTheGlobalFlagWorksAfterTheSubcommand covers S1: the flag selects
// the scope wherever it is written.
func TestProbeTheGlobalFlagWorksAfterTheSubcommand(t *testing.T) {
	home := probeHome(t)
	work := t.TempDir()
	t.Chdir(work)

	file := probeFile(t, work, "skill.yaml", "id: lint\nversion: 1.0.0\ndescription: Check code\n")
	if _, err := executeCapability(t, "capability", "skill", "register", "--global", "--file", file); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".pandorx", "capabilities.db")); err != nil {
		t.Fatalf("the global catalog is missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, ".pandorx", "pandorx.db")); !os.IsNotExist(err) {
		t.Fatal("the global scope touched the workspace catalog")
	}
}

// TestProbeTheTwoCatalogsDoNotLeakIntoEachOther covers S1: each catalog stays
// self consistent.
func TestProbeTheTwoCatalogsDoNotLeakIntoEachOther(t *testing.T) {
	probeHome(t)
	work := t.TempDir()
	t.Chdir(work)

	workspaceSkill := probeFile(t, work, "ws.yaml", "id: onlyws\nversion: 1.0.0\ndescription: Workspace\n")
	globalSkill := probeFile(t, work, "gl.yaml", "id: onlygl\nversion: 1.0.0\ndescription: Global\n")
	globalRole := probeFile(t, work, "globalrole.yaml", "id: globalrole\nversion: 1.0.0\nprovider: antigravity\nskill_ids:\n  - onlyws\n")
	workspaceRole := probeFile(t, work, "wsrole.yaml", "id: wsrole\nversion: 1.0.0\nprovider: antigravity\nskill_ids:\n  - onlygl\n")
	goodGlobalRole := probeFile(t, work, "good.yaml", "id: goodglobal\nversion: 1.0.0\nprovider: antigravity\nskill_ids:\n  - onlygl\n")

	if _, err := executeCapability(t, "capability", "skill", "register", "--file", workspaceSkill); err != nil {
		t.Fatalf("register the workspace skill: %v", err)
	}
	if _, err := executeCapability(t, "capability", "--global", "skill", "register", "--file", globalSkill); err != nil {
		t.Fatalf("register the global skill: %v", err)
	}
	if _, err := executeCapability(t, "capability", "--global", "profile", "register", "--file", globalRole); err == nil ||
		!strings.Contains(err.Error(), "onlyws") {
		t.Fatalf("the global catalog accepted a role that references a workspace capability: %v", err)
	}
	if _, err := executeCapability(t, "capability", "profile", "register", "--file", workspaceRole); err == nil ||
		!strings.Contains(err.Error(), "onlygl") {
		t.Fatalf("the workspace catalog accepted a role that references a global capability: %v", err)
	}
	if _, err := executeCapability(t, "capability", "--global", "profile", "register", "--file", goodGlobalRole); err != nil {
		t.Fatalf("the global catalog refused a role that references a global capability: %v", err)
	}
}

// TestProbeTheGlobalScopeDoesNotExposeMCPServerCRUD covers S1: legacy global
// catalog records remain outside the CLI management surface.
func TestProbeTheGlobalScopeDoesNotExposeMCPServerCRUD(t *testing.T) {
	home := probeHome(t)
	work := t.TempDir()
	t.Chdir(work)

	output, err := executeCapability(t, "capability", "--global", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output, "mcp-server") {
		t.Fatalf("global capability help still exposes MCP CRUD:\n%s", output)
	}
	if _, err := os.Stat(filepath.Join(home, ".pandorx")); !os.IsNotExist(err) {
		t.Fatal("an unavailable command opened or created the global catalog")
	}
}

// TestProbeTheGlobalScopeFailsCleanlyOnADuplicateAndOnAnAbsentRecord covers
// S1: the machine scope fails cleanly, exactly as the workspace scope does.
func TestProbeTheGlobalScopeFailsCleanlyOnADuplicateAndOnAnAbsentRecord(t *testing.T) {
	probeHome(t)
	work := t.TempDir()
	t.Chdir(work)

	file := probeFile(t, work, "skill.yaml", "id: lint\nversion: 1.0.0\ndescription: Check code\n")
	if _, err := executeCapability(t, "capability", "--global", "skill", "register", "--file", file); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := executeCapability(t, "capability", "--global", "skill", "register", "--file", file); err == nil ||
		!strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected the duplicate to be refused, got %v", err)
	}
	if _, err := executeCapability(t, "capability", "--global", "skill", "delete", "absent"); err == nil ||
		!strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected the absent record to be refused, got %v", err)
	}
}
