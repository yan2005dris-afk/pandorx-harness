package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/provisioner"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// newCapabilityCmd exposes the persistent capability catalog through the CLI.
// The command deliberately decodes directly into domain types so their YAML and
// JSON tags remain the single description of the file format. Validation is
// owned by manage_capabilities.Service.
func newCapabilityCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "capability",
		Short: "Manage the persistent capability catalog",
	}
	cmd.PersistentFlags().String("db", storageProjectDBPath(), "path to the SQLite capability database")
	cmd.PersistentFlags().Bool("global", false, "operate on the machine-scoped catalog instead of the workspace one")
	profileCmd := newCapabilityKindCmd("profile", "agent profiles", registerProfile, listProfiles, getProfile, func() capabilityValue { return &governance.AgentProfile{} })
	profileCmd.AddCommand(newCapabilitySeedCmd())
	skillKind := newCapabilityKindCmd("skill", "skills", registerSkill, listSkills, getSkill, func() capabilityValue { return &governance.Skill{} })
	skillKind.AddCommand(newSkillHarvestCmd(), newSkillAssignCmd(true), newSkillAssignCmd(false), newCapabilitySkillAddCmd(), newSkillLearnCmd())
	cmd.AddCommand(
		skillKind,
		newCapabilityCheckCmd(),
		newCapabilityInstallCmd(),
		newCapabilitySeedCatalogCmd(),
		profileCmd,
	)
	return cmd
}

// newCapabilityCheckCmd inspects the installation status of skills in the
// catalog and prints a status table.
func newCapabilityCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Check installation status of skills",
		Long:  "Checks whether the skill bodies referenced by the capability catalog are installed on this machine.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			sink, service, err := openCapabilityService(cmd)
			if err != nil {
				return err
			}
			defer sink.Close()

			if _, err := service.SeedBuiltinSkills(cmd.Context()); err != nil {
				return fmt.Errorf("seed builtin skills: %w", err)
			}

			skills, err := service.ListSkills(cmd.Context())
			if err != nil {
				return fmt.Errorf("list skills: %w", err)
			}

			provisionerSvc := NewProvisionerService(cmd.Context())
			statuses := provisionerSvc.CheckStatus(cmd.Context(), nil, skills)
			return writeCheckTable(cmd, statuses)
		},
	}
	return cmd
}

// newCapabilityInstallCmd installs a specific skill by id.
func newCapabilityInstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "install <id>",
		Short: "Install a missing skill",
		Long:  "Installs a missing skill by executing its declared install command. Use 'pandorx capability check' to see which skills are missing.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sink, service, err := openCapabilityService(cmd)
			if err != nil {
				return err
			}
			defer sink.Close()

			if _, err := service.SeedBuiltinSkills(cmd.Context()); err != nil {
				return fmt.Errorf("seed builtin skills: %w", err)
			}

			skills, err := service.ListSkills(cmd.Context())
			if err != nil {
				return fmt.Errorf("list skills: %w", err)
			}

			provisionerSvc := NewProvisionerService(cmd.Context())
			if err := provisionerSvc.InstallTool(cmd.Context(), args[0], nil, skills); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "installed %s\n", args[0])
			return nil
		},
	}
	return cmd
}

// NewProvisionerService creates a provisioner service backed by a real
// command runner that executes commands on the host.
func NewProvisionerService(_ context.Context) *provisioner.Service {
	return provisioner.NewService(hostCommandRunner{})
}

// hostCommandRunner runs commands on the host OS.
type hostCommandRunner struct{}

func (hostCommandRunner) Run(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func writeCheckTable(cmd *cobra.Command, statuses []provisioner.ToolStatus) error {
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "%-28s %-14s %-12s %s\n", "ID", "KIND", "STATUS", "INSTALL COMMAND")
	fmt.Fprintf(out, "%-28s %-14s %-12s %s\n", strings.Repeat("-", 28), strings.Repeat("-", 14), strings.Repeat("-", 12), strings.Repeat("-", 40))
	for _, st := range statuses {
		install := st.InstallCommand
		if install == "" {
			install = "-"
		}
		fmt.Fprintf(out, "%-28s %-14s %-12s %s\n", st.ID, st.Kind, st.Status, install)
	}
	return nil
}

// newCapabilitySeedCatalogCmd retires the legacy Pandorx MCP entry and installs
// the builtin skills into the catalog.
func newCapabilitySeedCatalogCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "seed-catalog",
		Short: "Retire the legacy Pandorx MCP entry and install builtin skills",
		Long: "Retires the legacy Pandorx MCP entry and installs builtin skills\n" +
			"into the capability catalog. Safe to run again: existing skills are\n" +
			"skipped and user-curated entries are left intact.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			sink, service, err := openCapabilityService(cmd)
			if err != nil {
				return err
			}
			defer sink.Close()
			if _, err := service.RetireMCPServers(cmd.Context()); err != nil {
				return fmt.Errorf("seed builtin mcp servers: %w", err)
			}
			if _, err := service.SeedBuiltinSkills(cmd.Context()); err != nil {
				return fmt.Errorf("seed builtin skills: %w", err)
			}
			return nil
		},
	}
}

// newCapabilitySeedCmd installs the roles pandorx ships into the catalog.
//
// The seed fills the gaps and never replaces a role the catalog already
// holds: the catalog is curated, and a project role wins over the global one,
// so replacing a curated role would spread the damage to every project that
// reads the machine catalog.
func newCapabilitySeedCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "seed",
		Short: "Install the roles pandorx ships into the catalog",
		Long: "Installs the roles pandorx ships into the catalog: the orchestrator, the\n" +
			"implementer and the reviewer. A role the catalog already holds is left\n" +
			"alone, so the seed can be run again without losing a curated role.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			sink, service, err := openCapabilityService(cmd)
			if err != nil {
				return err
			}
			defer sink.Close()
			result, err := service.SeedBuiltinRoles(cmd.Context())
			if err != nil {
				return err
			}
			return writeJSON(cmd, result)
		},
	}
}

type capabilityValue any
type registerCapability func(context.Context, *manage_capabilities.Service, capabilityValue) error
type listCapabilities func(context.Context, *manage_capabilities.Service) (capabilityValue, error)
type getCapability func(context.Context, *manage_capabilities.Service, string) (capabilityValue, error)
type deleteCapability func(context.Context, *manage_capabilities.Service, string) error

type capabilityDestination func() capabilityValue

func newCapabilityKindCmd(use, plural string, register registerCapability, list listCapabilities, get getCapability, destination capabilityDestination) *cobra.Command {
	cmd := &cobra.Command{Use: use, Short: "Manage " + plural}
	update := updateFor(use)
	remove := deleteFor(use)
	cmd.AddCommand(
		newCapabilityRegisterCmd(register, destination),
		newCapabilityUpdateCmd(update, destination),
		newCapabilityDeleteCmd(remove),
		newCapabilityListCmd(list),
		newCapabilityShowCmd(get),
	)
	return cmd
}

func newCapabilityRegisterCmd(register registerCapability, destination capabilityDestination) *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "register --file <path>",
		Short: "Register a capability from YAML or JSON",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if file == "" {
				return fmt.Errorf("--file is required")
			}
			sink, service, err := openCapabilityService(cmd)
			if err != nil {
				return err
			}
			defer sink.Close()
			value, err := decodeCapability(file, destination)
			if err != nil {
				return err
			}
			if err := register(cmd.Context(), service, value); err != nil {
				return err
			}
			return writeJSON(cmd, value)
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "YAML or JSON capability definition")
	return cmd
}

// decodeCapability selects the file decoder, while the destination type is
// selected by the command-specific register function. YAML also accepts JSON;
// using encoding/json for .json gives callers the usual JSON syntax errors.
func decodeCapability(path string, destination capabilityDestination) (capabilityValue, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read capability file: %w", err)
	}
	var value capabilityValue
	switch {
	case strings.EqualFold(strings.TrimPrefix(filepathExt(path), "."), "json"):
		value = destination()
		if err := json.Unmarshal(raw, value); err != nil {
			return nil, fmt.Errorf("parse capability JSON: %w", err)
		}
	default:
		value = destination()
		if err := yaml.Unmarshal(raw, value); err != nil {
			return nil, fmt.Errorf("parse capability YAML: %w", err)
		}
	}
	return dereferenceCapability(value), nil
}

// filepathExt is kept tiny here to make the parser's extension decision easy
// to test and to avoid treating a filename's contents as a secret.
func filepathExt(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '.' {
			return path[i:]
		}
		if path[i] == '/' || path[i] == '\\' {
			break
		}
	}
	return ""
}

func dereferenceCapability(value capabilityValue) capabilityValue {
	switch v := value.(type) {
	case *governance.Skill:
		return *v
	case *governance.MCPServer:
		return *v
	case *governance.AgentProfile:
		return *v
	default:
		return value
	}
}

func newCapabilityUpdateCmd(update registerCapability, destination capabilityDestination) *cobra.Command {
	var file string
	cmd := &cobra.Command{Use: "update --file <path>", Short: "Update a capability from YAML or JSON", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if file == "" {
			return fmt.Errorf("--file is required")
		}
		sink, service, err := openCapabilityService(cmd)
		if err != nil {
			return err
		}
		defer sink.Close()
		value, err := decodeCapability(file, destination)
		if err != nil {
			return err
		}
		if err := update(cmd.Context(), service, value); err != nil {
			return err
		}
		return writeJSON(cmd, value)
	}}
	cmd.Flags().StringVar(&file, "file", "", "YAML or JSON capability definition")
	return cmd
}

func newCapabilityDeleteCmd(remove deleteCapability) *cobra.Command {
	return &cobra.Command{Use: "delete <id>", Short: "Delete a capability", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		sink, service, err := openCapabilityService(cmd)
		if err != nil {
			return err
		}
		defer sink.Close()
		return remove(cmd.Context(), service, args[0])
	}}
}

func newCapabilityListCmd(list listCapabilities) *cobra.Command {
	return &cobra.Command{Use: "list", Short: "List capabilities as JSON", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		sink, service, err := openCapabilityService(cmd)
		if err != nil {
			return err
		}
		defer sink.Close()
		value, err := list(cmd.Context(), service)
		if err != nil {
			return err
		}
		return writeJSON(cmd, value)
	}}
}

func newCapabilityShowCmd(get getCapability) *cobra.Command {
	return &cobra.Command{Use: "show <id>", Short: "Show a capability as JSON", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		sink, service, err := openCapabilityService(cmd)
		if err != nil {
			return err
		}
		defer sink.Close()
		value, err := get(cmd.Context(), service, args[0])
		if err != nil {
			return err
		}
		return writeJSON(cmd, value)
	}}
}

// openCapabilityService opens the catalog the command operates on: the
// machine-scoped one when --global is given, the workspace one otherwise.
//
// The two catalogs are separate files, so both can be open at the same time,
// and the same file is never open twice. The path of the global catalog is
// not configurable: it is the home of the user, and a catalog that can be
// pointed anywhere is not the trust of the machine.
func openCapabilityService(cmd *cobra.Command) (*orchsqlite.BoltSink, *manage_capabilities.Service, error) {
	global, err := cmd.Flags().GetBool("global")
	if err != nil {
		return nil, nil, err
	}
	path, err := cmd.Flags().GetString("db")
	if err != nil {
		return nil, nil, err
	}
	if global && cmd.Flags().Changed("db") {
		return nil, nil, fmt.Errorf("--global and --db are mutually exclusive: the global catalog lives in %s and its path is not configurable",
			globalCatalogLocation())
	}
	if global {
		sink, err := orchsqlite.OpenGlobalCatalog("")
		if err != nil {
			return nil, nil, err
		}
		service, err := manage_capabilities.NewService(sink)
		if err != nil {
			sink.Close()
			return nil, nil, err
		}
		// The scope of a machine-level write is worth stating out loud: the
		// user is about to change what every project of this machine trusts.
		fmt.Fprintf(cmd.ErrOrStderr(), "pandorx: using the global catalog at %s\n", globalCatalogLocation())
		return sink, service, nil
	}
	sink, err := orchsqlite.Open(path)
	if err != nil {
		return nil, nil, err
	}
	service, err := manage_capabilities.NewService(sink)
	if err != nil {
		sink.Close()
		return nil, nil, err
	}
	return sink, service, nil
}

// globalCatalogLocation reports the path of the machine-scoped catalog, for
// the messages that name the scope.
func globalCatalogLocation() string {
	path, err := orchsqlite.GlobalCatalogPath("")
	if err != nil {
		return "the home-scoped catalog"
	}
	return path
}

func writeJSON(cmd *cobra.Command, value any) error {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), string(encoded))
	return err
}

func registerSkill(ctx context.Context, service *manage_capabilities.Service, value capabilityValue) error {
	return service.RegisterSkill(ctx, value.(governance.Skill))
}
func registerProfile(ctx context.Context, service *manage_capabilities.Service, value capabilityValue) error {
	return service.RegisterAgentProfile(ctx, value.(governance.AgentProfile))
}
func updateFor(kind string) registerCapability {
	switch kind {
	case "skill":
		return func(ctx context.Context, s *manage_capabilities.Service, v capabilityValue) error {
			return s.UpdateSkill(ctx, v.(governance.Skill))
		}
	default:
		return func(ctx context.Context, s *manage_capabilities.Service, v capabilityValue) error {
			return s.UpdateAgentProfile(ctx, v.(governance.AgentProfile))
		}
	}
}
func deleteFor(kind string) deleteCapability {
	switch kind {
	case "skill":
		return func(ctx context.Context, s *manage_capabilities.Service, id string) error {
			return s.DeleteSkill(ctx, id)
		}
	default:
		return func(ctx context.Context, s *manage_capabilities.Service, id string) error {
			return s.DeleteAgentProfile(ctx, id)
		}
	}
}
func listSkills(ctx context.Context, service *manage_capabilities.Service) (capabilityValue, error) {
	return service.ListSkills(ctx)
}
func listProfiles(ctx context.Context, service *manage_capabilities.Service) (capabilityValue, error) {
	return service.ListAgentProfiles(ctx)
}
func getSkill(ctx context.Context, service *manage_capabilities.Service, id string) (capabilityValue, error) {
	return service.GetSkill(ctx, id)
}
func getProfile(ctx context.Context, service *manage_capabilities.Service, id string) (capabilityValue, error) {
	return service.GetAgentProfile(ctx, id)
}

// storageProjectDBPath returns the default project database path for the
// capability catalog, resolving through the centralized storage layout.
func storageProjectDBPath() string {
	path, err := storage.ProjectDBPath("")
	if err != nil {
		return ".pandorx/pandorx.db"
	}
	return path
}
