package cli_test

import (
	"bytes"
	"context"
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/cli"
	"github.com/yan2005dris-afk/pandorx/internal/config"
	"github.com/yan2005dris-afk/pandorx/internal/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/provider/mock"
)

func TestBuildDelegationConfigSuccess(t *testing.T) {
	work := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)

	cmd := &cobra.Command{}
	var errBuf bytes.Buffer
	cmd.SetErr(&errBuf)

	dbPath := filepath.Join(work, ".pandorx", "pandorx.db")
	opts := cli.DelegationOptions{
		DBPath:       dbPath,
		WorkspaceDir: work,
		Providers:    []runner.Provider{mock.New()},
		WarnPrefix:   "pandorx delegate",
	}

	cfg, sink, closeFn, err := cli.BuildDelegationConfig(cmd, opts)
	if err != nil {
		t.Fatalf("BuildDelegationConfig failed: %v", err)
	}
	defer closeFn()

	if sink == nil {
		t.Fatal("expected non-nil sink")
	}
	if cfg.Providers == nil || cfg.Providers["mock"] == nil {
		t.Fatal("expected provider 'mock' to be present in Config.Providers")
	}
	if cfg.Catalog == nil {
		t.Fatal("expected non-nil Catalog")
	}
	if cfg.Sink == nil {
		t.Fatal("expected non-nil Sink in Config")
	}
	if cfg.WorkspaceDir != work {
		t.Fatalf("cfg.WorkspaceDir = %q, want %q", cfg.WorkspaceDir, work)
	}
	if cfg.Authorization == nil {
		t.Fatal("expected non-nil Authorization")
	}
	if _, ok := cfg.ContextRetriever.(runner.RecallContextProvider); !ok {
		t.Fatal("delegation composition does not expose approved-memory Recall with usage recording")
	}
	if cfg.Board == nil {
		t.Fatal("expected non-nil Board")
	}
}

func TestBuildDelegationConfigUnavailableGlobalCatalogFallsBackWithoutAuthorizing(t *testing.T) {
	for _, tc := range []struct {
		name       string
		warnPrefix string
	}{
		{name: "CLI delegate prefix", warnPrefix: "pandorx delegate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			t.Chdir(work)
			t.Setenv("HOME", "") // unresolvable home simulates unavailable global catalog and machine policy

			dbPath := filepath.Join(work, ".pandorx", "pandorx.db")

			// Seed the project catalog with the roles and write a project
			// allowance: the project can restrict the machine trust, not
			// create it.
			initialSink, err := runner.Open(dbPath)
			if err != nil {
				t.Fatalf("open initial sink: %v", err)
			}
			svc, err := capabilities.NewCapabilityService(initialSink)
			if err != nil {
				t.Fatalf("manage capabilities service: %v", err)
			}
			for _, id := range []string{"implementer", "reviewer"} {
				if err := svc.RegisterAgentProfile(context.Background(), capabilities.AgentProfile{
					ID: id, Version: "1.0.0", Description: id + " work", Provider: "mock", Model: "a-model",
				}); err != nil {
					t.Fatalf("register agent profile %q: %v", id, err)
				}
			}
			_ = initialSink.Close()

			projectPolicyStore := config.NewDelegationPolicyStoreFS(config.ProjectDelegationPolicyPath("."))
			if err := projectPolicyStore.Save(config.DelegationPolicy{Allowed: true, Reason: "trusted in project"}); err != nil {
				t.Fatalf("save project policy: %v", err)
			}

			cmd := &cobra.Command{}
			var errBuf bytes.Buffer
			cmd.SetErr(&errBuf)

			opts := cli.DelegationOptions{
				DBPath:       dbPath,
				WorkspaceDir: work,
				Providers:    []runner.Provider{mock.New()},
				WarnPrefix:   tc.warnPrefix,
			}

			cfg, sink, closeFn, err := cli.BuildDelegationConfig(cmd, opts)
			if err != nil {
				t.Fatalf("BuildDelegationConfig failed: %v", err)
			}
			defer closeFn()

			if sink == nil || cfg.Catalog == nil {
				t.Fatal("expected non-nil sink and catalog")
			}

			errOutput := errBuf.String()
			wantCatalogWarn := tc.warnPrefix + ": the global catalog is not available"
			if !strings.Contains(errOutput, wantCatalogWarn) {
				t.Errorf("expected warning %q, got: %s", wantCatalogWarn, errOutput)
			}
			wantPolicyWarn := tc.warnPrefix + ": the machine delegation policy is not available"
			if !strings.Contains(errOutput, wantPolicyWarn) {
				t.Errorf("expected warning %q, got: %s", wantPolicyWarn, errOutput)
			}

			// The project policy can restrict the machine trust, not create
			// it: without a machine policy the delegation is refused even
			// though the project allowed it.
			_, err = delegation.DelegationService(cfg).Execute(context.Background(), delegation.DelegateRequest{
				Role: "implementer",
				Task: "say hello",
			})
			if !errors.Is(err, runner.ErrNotAuthorized) {
				t.Fatalf("a project policy authorized the delegation without the machine: %v", err)
			}
		})
	}
}

func TestBuildDelegationConfigReadsTheRoleAssignments(t *testing.T) {
	work := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)

	machine, err := config.NewMachineConfigStoreFS("")
	if err != nil {
		t.Fatalf("machine config store: %v", err)
	}
	service := config.NewConfigService(machine, config.NewConfigStoreFS(work))
	if err := service.SetMachineRoleAssignments(context.Background(), config.RoleAssignments{
		ReviewerModel: "junie/junie-lite",
	}); err != nil {
		t.Fatalf("set role assignments: %v", err)
	}

	cmd := &cobra.Command{}
	cmd.SetErr(&bytes.Buffer{})
	cfg, _, closeFn, err := cli.BuildDelegationConfig(cmd, cli.DelegationOptions{
		DBPath:       filepath.Join(work, ".pandorx", "pandorx.db"),
		WorkspaceDir: work,
		Providers:    []runner.Provider{mock.New()},
		WarnPrefix:   "pandorx delegate",
	})
	if err != nil {
		t.Fatalf("BuildDelegationConfig failed: %v", err)
	}
	defer closeFn()

	if cfg.RoleAssignments.ReviewerModel != "junie/junie-lite" {
		t.Fatalf("reviewer assignment = %q, want junie/junie-lite", cfg.RoleAssignments.ReviewerModel)
	}
	if got := cfg.ModelProviders["junie/junie-lite"]; got != "junie" {
		t.Fatalf("provider of junie/junie-lite = %q, want junie", got)
	}
}
