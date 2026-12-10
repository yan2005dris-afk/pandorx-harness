package manage_config_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func probeWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func probeClearEnv(t *testing.T) {
	t.Helper()
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
}

// PROBE P1 (S2/INV3): a hand-written project credential is NOT read.
func TestProbeP1_ProjectCredentialIsNotRead(t *testing.T) {
	probeClearEnv(t)
	home, ws := t.TempDir(), t.TempDir()
	probeWrite(t, filepath.Join(ws, ".pandorx", "config.json"),
		`{"schema_version":1,"api_keys":{"gemini":"project-key","claude":"project-claude","openai":"project-openai"}}`)
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("machine store: %v", err)
	}
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
	for _, p := range []string{"gemini", "claude", "openai"} {
		key, err := svc.GetAPIKey(context.Background(), p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if key != "" {
			t.Errorf("%s: resolved %q, want empty (a project credential is not read)", p, key)
		}
	}
}

// PROBE P2 (S2): the machine wins over a hand-written project credential.
func TestProbeP2_MachineWinsOverProjectCredential(t *testing.T) {
	probeClearEnv(t)
	home, ws := t.TempDir(), t.TempDir()
	probeWrite(t, filepath.Join(ws, ".pandorx", "config.json"),
		`{"schema_version":1,"api_keys":{"gemini":"project-key"}}`)
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("machine store: %v", err)
	}
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
	if err := svc.SetAPIKey(context.Background(), "gemini", "machine-key"); err != nil {
		t.Fatalf("set: %v", err)
	}
	key, err := svc.GetAPIKey(context.Background(), "gemini")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if key != "machine-key" {
		t.Errorf("resolved %q, want machine-key", key)
	}
}

// PROBE P3 (S2/INV4): the environment is the fallback for every provider.
func TestProbeP3_EnvironmentFallback(t *testing.T) {
	cases := []struct{ provider, env, value string }{
		{"claude", "ANTHROPIC_API_KEY", "env-anthropic"},
		{"gemini", "GEMINI_API_KEY", "env-gemini"},
		{"gemini", "GOOGLE_API_KEY", "env-google"},
		{"openai", "OPENAI_API_KEY", "env-openai"},
	}
	for _, c := range cases {
		t.Run(c.provider+"_"+c.env, func(t *testing.T) {
			probeClearEnv(t)
			t.Setenv(c.env, c.value)
			home, ws := t.TempDir(), t.TempDir()
			machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
			if err != nil {
				t.Fatalf("machine store: %v", err)
			}
			svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
			key, err := svc.GetAPIKey(context.Background(), c.provider)
			if err != nil {
				t.Fatalf("get: %v", err)
			}
			if key != c.value {
				t.Errorf("resolved %q, want %q", key, c.value)
			}
		})
	}
}

// PROBE P4 (S2): the machine credential wins over the environment.
func TestProbeP4_MachineWinsOverEnvironment(t *testing.T) {
	probeClearEnv(t)
	t.Setenv("ANTHROPIC_API_KEY", "env-anthropic")
	home, ws := t.TempDir(), t.TempDir()
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("machine store: %v", err)
	}
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
	if err := svc.SetAPIKey(context.Background(), "claude", "machine-key"); err != nil {
		t.Fatalf("set: %v", err)
	}
	key, _ := svc.GetAPIKey(context.Background(), "claude")
	if key != "machine-key" {
		t.Errorf("resolved %q, want machine-key", key)
	}
}

// PROBE P5 (S2/INV5): the role assignments layer as the spec says.
func TestProbeP5_RoleAssignmentLayering(t *testing.T) {
	t.Run("machine is authoritative over legacy project assignments", func(t *testing.T) {
		home, ws := t.TempDir(), t.TempDir()
		probeWrite(t, filepath.Join(home, ".pandorx", "config.json"),
			`{"schema_version":1,"role_assignments":{"orchestrator_model":"machine-orch","implementer_model":"machine-impl","reviewer_model":"machine-rev"}}`)
		probeWrite(t, filepath.Join(ws, ".pandorx", "config.json"),
			`{"schema_version":1,"role_assignments":{"orchestrator_model":"project-orch","implementer_model":"project-impl","reviewer_model":"project-rev"}}`)
		machine, _ := manageconfigfs.NewMachineConfigStoreFS(home)
		svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
		a, err := svc.GetRoleAssignments(context.Background())
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if a.OrchestratorModel != "machine-orch" || a.ImplementerModel != "machine-impl" || a.ReviewerModel != "machine-rev" {
			t.Errorf("resolved %+v, want the machine assignments", a)
		}
	})
	t.Run("legacy project without machine assignments falls back cleanly", func(t *testing.T) {
		home, ws := t.TempDir(), t.TempDir()
		probeWrite(t, filepath.Join(ws, ".pandorx", "config.json"),
			`{"schema_version":1,"role_assignments":{"orchestrator_model":"project-orch","implementer_model":"project-impl","reviewer_model":"project-rev"}}`)
		machine, _ := manageconfigfs.NewMachineConfigStoreFS(home)
		svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
		a, err := svc.GetRoleAssignments(context.Background())
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if a.OrchestratorModel != "project-orch" || a.ImplementerModel != "project-impl" || a.ReviewerModel != "project-rev" {
			t.Errorf("resolved %+v, want the project assignments", a)
		}
	})
	t.Run("project without assignments inherits the machine", func(t *testing.T) {
		home, ws := t.TempDir(), t.TempDir()
		probeWrite(t, filepath.Join(home, ".pandorx", "config.json"),
			`{"schema_version":1,"role_assignments":{"orchestrator_model":"machine-orch","implementer_model":"machine-impl","reviewer_model":"machine-rev"}}`)
		machine, _ := manageconfigfs.NewMachineConfigStoreFS(home)
		svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
		a, err := svc.GetRoleAssignments(context.Background())
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if a.OrchestratorModel != "machine-orch" || a.ImplementerModel != "machine-impl" || a.ReviewerModel != "machine-rev" {
			t.Errorf("resolved %+v, want the machine assignments", a)
		}
	})
	t.Run("neither yields the domain defaults", func(t *testing.T) {
		home, ws := t.TempDir(), t.TempDir()
		machine, _ := manageconfigfs.NewMachineConfigStoreFS(home)
		svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
		a, err := svc.GetRoleAssignments(context.Background())
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if a.OrchestratorModel != governance.DefaultOrchestratorModel ||
			a.ImplementerModel != governance.DefaultImplementerModel ||
			a.ReviewerModel != governance.DefaultReviewerModel {
			t.Errorf("resolved %+v, want the domain defaults", a)
		}
	})
}

// PROBE P6 (S1/INV1): SetAPIKey writes the machine and never the project.
func TestProbeP6_SetKeyWritesOnlyTheMachine(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	machine, _ := manageconfigfs.NewMachineConfigStoreFS(home)
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
	if err := svc.SetAPIKey(context.Background(), "gemini", "k"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".pandorx", "config.json")); err != nil {
		t.Fatalf("the machine holds no configuration: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, ".pandorx", "config.json")); err == nil {
		t.Error("the project holds a configuration: a credential leaked into the project")
	}
}

// PROBE P7: SetRoleAssignments writes the machine, not the project.
func TestProbeP7_SetRoleAssignmentsWritesTheMachine(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	machine, _ := manageconfigfs.NewMachineConfigStoreFS(home)
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
	if err := svc.SetRoleAssignments(context.Background(), governance.RoleAssignments{ImplementerModel: "m"}); err != nil {
		t.Fatalf("set: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".pandorx", "config.json")); err != nil {
		t.Errorf("the machine holds no configuration: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, ".pandorx", "config.json")); err == nil {
		t.Error("the project holds a configuration: role assignments must be centralized in machine config")
	}
}

// PROBE P8 (S3): the combined catalog merges the project and the machine.
func TestProbeP8_CombinedCatalogMerges(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	probeWrite(t, filepath.Join(home, ".pandorx", "config.json"),
		`{"schema_version":1,"custom_models":[{"id":"machine-model","provider":"gemini","display_name":"MM","input_cost_per_m_token":1,"output_cost_per_m_token":1}]}`)
	probeWrite(t, filepath.Join(ws, ".pandorx", "config.json"),
		`{"schema_version":1,"custom_models":[{"id":"project-model","provider":"gemini","display_name":"PM","input_cost_per_m_token":1,"output_cost_per_m_token":1}]}`)
	machine, _ := manageconfigfs.NewMachineConfigStoreFS(home)
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
	cat, err := svc.GetCombinedCatalog(context.Background())
	if err != nil {
		t.Fatalf("combined: %v", err)
	}
	ids := map[string]bool{}
	for _, m := range cat {
		ids[m.ID] = true
	}
	if !ids["project-model"] || !ids["machine-model"] {
		t.Errorf("the catalog %v lacks the custom models", ids)
	}
}
