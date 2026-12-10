package antigravity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func TestMaterializeSettings_CreatesSettingsWithWorkerPermissions(t *testing.T) {
	ws := t.TempDir()

	req := run_flow.ProviderRequest{
		WorkspaceDir: ws,
		Vars:         map[string]string{"role": "implementer"},
	}

	m, err := materializeSettings(ws, req)
	if err != nil {
		t.Fatalf("materializeSettings: %v", err)
	}

	if m.Path == "" {
		t.Fatal("expected non-empty settings path")
	}

	data, err := os.ReadFile(m.Path)
	if err != nil {
		t.Fatalf("read materialized settings: %v", err)
	}

	var parsed struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal materialized settings: %v", err)
	}

	hasWrite := false
	hasCommand := false
	hasMCP := false
	for _, perm := range parsed.Permissions.Allow {
		if perm == "write_file(*)" {
			hasWrite = true
		}
		if perm == "command(*)" {
			hasCommand = true
		}
		if perm == "mcp(*)" {
			hasMCP = true
		}
	}

	if !hasWrite || !hasCommand || !hasMCP {
		t.Errorf("missing expected permissions for implementer: %v", parsed.Permissions.Allow)
	}

	// Verify Cleanup removes directory and file
	dir := filepath.Dir(m.Path)
	if err := m.Cleanup(); err != nil {
		t.Fatalf("cleanup failed: %v", err)
	}

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("expected dir %s to be removed after cleanup, err: %v", dir, err)
	}
}

func TestMaterializeSettings_ReviewerDoesNotGetWritePermission(t *testing.T) {
	ws := t.TempDir()

	req := run_flow.ProviderRequest{
		WorkspaceDir: ws,
		Lens:         orchestration.LensSpecsContract,
	}

	m, err := materializeSettings(ws, req)
	if err != nil {
		t.Fatalf("materializeSettings: %v", err)
	}
	defer func() { _ = m.Cleanup() }()

	data, err := os.ReadFile(m.Path)
	if err != nil {
		t.Fatalf("read materialized settings: %v", err)
	}

	var parsed struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for _, perm := range parsed.Permissions.Allow {
		if perm == "write_file(*)" {
			t.Errorf("reviewer should not receive write_file(*) permission: %v", parsed.Permissions.Allow)
		}
	}
}
