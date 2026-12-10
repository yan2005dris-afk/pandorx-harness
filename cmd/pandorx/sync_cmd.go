// This file owns the `pandorx sync` command: it refreshes the skills,
// prompts and MCP configurations of every agent pandorx already installed,
// without re-running the setup flow.
//
// It is a thin seam over the sync service: the composition happens here,
// at the root of the CLI, and the service does the work.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	agentsfs "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	agentshost "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/host"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"

	"github.com/spf13/cobra"
)

// syncService is the interface the sync command needs: refresh the
// configurations of already-installed agents.
//
// Kept as an interface so tests can substitute a stub without touching the
// filesystem or the manifest.
type syncService interface {
	Sync(ctx context.Context, req apply_skills.Request) (*apply_skills.SyncReport, error)
}

// syncServiceBuilder builds the real sync service. Tests swap it for a stub.
type syncServiceBuilder func() (syncService, error)

// buildSyncService is the production builder; replaced in tests.
var buildSyncService syncServiceBuilder = defaultBuildSyncService

// defaultBuildSyncService wires the sync service against the real manifest
// store, catalog and environment, seeding/migrating the global catalog first
// when possible so legacy MCP server or skill definitions are updated.
func defaultBuildSyncService() (syncService, error) {
	if sink, err := orchsqlite.OpenGlobalCatalog(""); err == nil {
		if svc, err := manage_capabilities.NewService(sink); err == nil {
			_, _ = svc.RetireMCPServers(context.Background())
			_, _ = svc.SeedBuiltinSkills(context.Background())
		}
		_ = sink.Close()
	}
	return apply_skills.NewSyncService(
		agentsfs.NewManifestStoreFS(),
		orchsqlite.NewGlobalCatalogReader(""),
		agentshost.NewEnvironmentHost(),
		agents.Registry(),
	), nil
}

// NewSyncCmd returns the cobra command for `pandorx sync`.
//
// The command reads the manifest of the machine, finds the agents pandorx
// already installed, and re-applies their skills and MCP configurations.
// It never touches agents the person did not choose during setup.
func NewSyncCmd() *cobra.Command {
	var dryRun bool
	var adoptPandorxSkills bool
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Synchronize configurations to already-installed agents",
		Long: `sync refreshes the skills, prompts and MCP configurations of every
agent pandorx already installed, without re-running the setup flow.

It reads the manifest of the machine: the agents pandorx published to are
considered installed, and only they are refreshed. Agents the person never
chose are left untouched.

With --dry-run the command reports what would change without writing anything.

With --adopt-pandorx-skills the command backs up and adopts divergent builtin
Pandorx skills selected in the manifest.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSyncWithOptions(cmd.Context(), cmd.OutOrStdout(), cmd.OutOrStderr(), dryRun, adoptPandorxSkills)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be synchronized without writing anything")
	cmd.Flags().BoolVar(&adoptPandorxSkills, "adopt-pandorx-skills", false, "back up and adopt selected builtin Pandorx skills")
	return cmd
}

// runSync executes the synchronization and prints the report as JSON.
func runSync(ctx context.Context, out, errOut io.Writer, dryRun bool) error {
	return runSyncWithOptions(ctx, out, errOut, dryRun, false)
}

func runSyncWithOptions(ctx context.Context, out, errOut io.Writer, dryRun, adoptPandorxSkills bool) error {
	service, err := buildSyncService()
	if err != nil {
		return err
	}
	enabled, nativeAgents, nativeRoleModels, nativeProviderRoleModels, err := machineDelegationMode()
	if err != nil {
		return err
	}
	report, err := service.Sync(ctx, apply_skills.Request{
		DryRun:                   dryRun,
		AdoptPandorxSkills:       adoptPandorxSkills,
		MultiProviderDelegation:  &enabled,
		NativeAgents:             nativeAgents,
		NativeRoleModels:         nativeRoleModels,
		NativeProviderRoleModels: nativeProviderRoleModels,
	})
	if err != nil {
		return err
	}
	return writeSyncReport(out, report)
}

// machineDelegationMode reads the delegation mode, native subagent map, and
// native role model tiers/overrides of the machine.
func machineDelegationMode() (bool, map[string]map[string]string, map[string]string, map[string]map[string]string, error) {
	machine, err := manageconfigfs.NewMachineConfigStoreFS("")
	if err != nil {
		return false, nil, nil, nil, fmt.Errorf("the configuration of the machine: %w", err)
	}
	service := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS("."))
	enabled, err := service.IsMultiProviderDelegationEnabled(context.Background())
	if err != nil {
		return false, nil, nil, nil, err
	}
	nativeAgents, err := service.NativeAgents(context.Background())
	if err != nil {
		return false, nil, nil, nil, err
	}
	nativeRoleModels, err := service.NativeRoleModels(context.Background())
	if err != nil {
		return false, nil, nil, nil, err
	}
	nativeProviderRoleModels, err := service.NativeProviderRoleModels(context.Background())
	return enabled, nativeAgents, nativeRoleModels, nativeProviderRoleModels, err
}

// multiProviderEnabled reads the saved multi-provider delegation decision
// from the machine configuration. Absent means enabled.
func multiProviderEnabled() (bool, error) {
	machine, err := manageconfigfs.NewMachineConfigStoreFS("")
	if err != nil {
		return false, fmt.Errorf("the configuration of the machine: %w", err)
	}
	service := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS("."))
	return service.IsMultiProviderDelegationEnabled(context.Background())
}

// writeSyncReport prints the sync report as JSON.
func writeSyncReport(out io.Writer, report *apply_skills.SyncReport) error {
	payload, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(payload))
	return err
}
