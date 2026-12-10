package antigravity

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// materializedSettings represents an ephemeral settings configuration file
// generated for a single agy session.
type materializedSettings struct {
	// Path is the absolute path to the generated settings.json file.
	Path string
	// Cleanup removes the ephemeral directory and file. Safe to call multiple times.
	Cleanup func() error
}

type settingsPayload struct {
	Permissions permissionsBlock `json:"permissions"`
}

type permissionsBlock struct {
	Allow []string `json:"allow"`
}

// materializeSettings renders an ephemeral settings.json with a permission policy
// derived from the role and request capabilities.
func materializeSettings(workspaceDir string, req run_flow.ProviderRequest) (materializedSettings, error) {
	if workspaceDir == "" {
		workspaceDir = "."
	}

	nonceBytes := make([]byte, 8)
	if _, err := rand.Read(nonceBytes); err != nil {
		return materializedSettings{}, fmt.Errorf("antigravity: generate nonce: %w", err)
	}
	runID := hex.EncodeToString(nonceBytes)

	dir := filepath.Join(workspaceDir, ".pandorx", "materialized", ProviderName, "run-"+runID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return materializedSettings{}, fmt.Errorf("antigravity: create materialized dir: %w", err)
	}

	cleanup := func() error {
		return os.RemoveAll(dir)
	}

	// Determine role identifier from CapabilityRecords if present, or Vars
	roleID := ""
	if req.CapabilityRecords != nil && req.CapabilityRecords.Profile.ID != "" {
		roleID = req.CapabilityRecords.Profile.ID
	} else if r, ok := req.Vars["role"]; ok {
		roleID = r
	} else if req.Lens != "" {
		roleID = "reviewer"
	}

	// Derive permissions: implementer / planner / orchestrator get write permissions.
	// Reviewer / lens get read-only permissions (command + mcp).
	var allow []string
	switch strings.ToLower(strings.TrimSpace(roleID)) {
	case "reviewer", "review":
		allow = []string{
			"command(*)",
			"mcp(*)",
		}
	default:
		// Default to full worker capabilities: command, mcp, write_file
		allow = []string{
			"command(*)",
			"mcp(*)",
			"write_file(*)",
		}
	}

	payload := settingsPayload{
		Permissions: permissionsBlock{
			Allow: allow,
		},
	}

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		_ = cleanup()
		return materializedSettings{}, fmt.Errorf("antigravity: marshal settings: %w", err)
	}

	filePath := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(filePath, data, 0o600); err != nil {
		_ = cleanup()
		return materializedSettings{}, fmt.Errorf("antigravity: write settings: %w", err)
	}

	return materializedSettings{
		Path:    filePath,
		Cleanup: cleanup,
	}, nil
}
