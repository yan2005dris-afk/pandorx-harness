package manage_capabilities

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// SeedResult reports what a seed did.
type SeedResult struct {
	// Seeded holds the identifiers of the capabilities the seed installed.
	Seeded []string `json:"seeded" yaml:"seeded"`
	// Skipped holds the identifiers of the capabilities the catalog already held.
	Skipped []string `json:"skipped" yaml:"skipped"`
	// Retired holds the identifiers of the capabilities the seed took out of
	// the catalog: pandorx had offered them, the person never touched them,
	// and pandorx does not offer them anymore.
	Retired []string `json:"retired" yaml:"retired"`
}

// SeedBuiltinRoles installs the roles pandorx ships into the catalog.
//
// A role the catalog already holds is left alone. The catalog is curated, and
// a seed that replaced a curated role would silently undo the work of the
// person who curated it — and a project role wins over the global one, so the
// damage would spread to every project that reads the machine catalog.
//
// The seed is therefore idempotent and never destructive: it fills the gaps
// and leaves the curation alone.
//
// The roles declare the skills they bring, and a role cannot point at a skill
// the catalog does not hold: the registration refuses it. The seed brings
// those skills first. The order of the screens is not the order of the
// catalog — the roles are seeded before the screen of the skills is even
// opened — and a seed that depends on the order of the screens breaks the
// first time somebody calls it from the command line.
func (s *Service) SeedBuiltinRoles(ctx context.Context) (SeedResult, error) {
	roles := governance.BuiltinRoles()
	if err := s.seedTheSkillsOfTheRoles(ctx, roles); err != nil {
		return SeedResult{}, fmt.Errorf("seed builtin roles: %w", err)
	}

	existing, err := s.repository.ListAgentProfiles(ctx)
	if err != nil {
		return SeedResult{}, fmt.Errorf("seed builtin roles: list the roles: %w", err)
	}
	held := make(map[string]bool, len(existing))
	for _, profile := range existing {
		held[profile.ID] = true
	}

	byID := make(map[string]governance.AgentProfile, len(roles))
	ids := make([]string, 0, len(roles))
	for _, role := range roles {
		byID[role.ID] = role
		ids = append(ids, role.ID)
	}
	return s.seed(ctx, "roles", ids, held, func(ctx context.Context, id string) error {
		return s.repository.RegisterAgentProfile(ctx, byID[id])
	})
}

// seedTheSkillsOfTheRoles makes sure the catalog holds the skills the roles
// bring.
//
// It is additive like every seed: a skill the catalog already holds is the
// curation of the machine, and it is left alone. A skill that pandorx does
// not ship is an error, because a role cannot bring a skill nobody can
// install.
func (s *Service) seedTheSkillsOfTheRoles(ctx context.Context, roles []governance.AgentProfile) error {
	builtin := map[string]governance.Skill{}
	for _, skill := range governance.BuiltinSkills() {
		builtin[skill.ID] = skill
	}
	held, err := s.repository.ListSkills(ctx)
	if err != nil {
		return fmt.Errorf("list the skills: %w", err)
	}
	existing := map[string]bool{}
	for _, skill := range held {
		existing[skill.ID] = true
	}

	for _, role := range roles {
		for _, id := range role.SkillIDs {
			if existing[id] {
				continue
			}
			skill, ok := builtin[id]
			if !ok {
				return fmt.Errorf("the role %q brings the skill %q, which pandorx does not ship", role.ID, id)
			}
			if err := s.repository.RegisterSkill(ctx, skill); err != nil {
				return fmt.Errorf("register the skill %q: %w", id, err)
			}
			existing[id] = true
		}
	}
	return nil
}

// RetireMCPServers takes out of the catalog the MCP servers Pandorx used to
// ship and does not ship anymore —its own `pandorx mcp stdio` included, now
// that Pandorx is CLI-only— when the catalog still holds them untouched.
// Pandorx ships no MCP servers: the ones the catalog holds are the person's.
func (s *Service) RetireMCPServers(ctx context.Context) (SeedResult, error) {
	existing, err := s.repository.ListMCPServers(ctx)
	if err != nil {
		return SeedResult{}, fmt.Errorf("retire MCP servers: list the servers: %w", err)
	}
	retired, err := s.retireWhatPandorxOfferedAndNobodyTouched(ctx, existing)
	if err != nil {
		return SeedResult{}, fmt.Errorf("retire MCP servers: %w", err)
	}
	return SeedResult{Retired: retired}, nil
}

// retireWhatPandorxOfferedAndNobodyTouched takes out of the catalog the
// capabilities pandorx used to offer and that the catalog still holds
// untouched.
//
// A capability the person edited is hers, and it stays: the retirement says
// so instead of deleting the work of the person. A capability a role
// references cannot be retired either —the role would break— so it stays and
// the retirement says why.
//
// The comparison is exact. The record in the catalog has to be the same record
// that pandorx shipped, field by field; one changed field is one edit, and
// one edit is enough for the capability to be hers.
func (s *Service) retireWhatPandorxOfferedAndNobodyTouched(ctx context.Context, servers []governance.MCPServer) ([]string, error) {
	retired := []string{}
	definitions := governance.RetiredMCPServers()
	for _, current := range servers {
		matchesShippedDefinition := false
		for _, definition := range definitions {
			if current.ID == definition.ID && sameMCPServer(current, definition) {
				matchesShippedDefinition = true
				break
			}
		}
		if !matchesShippedDefinition {
			// The person edited it: it is hers now.
			continue
		}
		if err := s.repository.DeleteMCPServer(ctx, current.ID); err != nil {
			if errors.Is(err, governance.ErrMCPServerReferenced) {
				continue
			}
			return nil, fmt.Errorf("retire MCP server %q: %w", current.ID, err)
		}
		retired = append(retired, current.ID)
	}

	return retired, nil
}

// sameMCPServer says whether two records are the same record.
//
// The comparison is over the canonical JSON, so every field is compared and
// the order of the maps does not matter.
func sameMCPServer(a, b governance.MCPServer) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	if err != nil {
		return false
	}
	return bytes.Equal(left, right)
}

// mcpSameExceptBinaryInstallCommand reports whether two MCP servers are the
// same except for their Binary, InstallCommand, and Dependencies fields. Used
// to decide whether a legacy server entry is still the one pandorx published
// (and can be migrated) or one the person edited (and must be left alone).
func mcpSameExceptBinaryInstallCommand(a, b governance.MCPServer) bool {
	a.Binary = ""
	a.InstallCommand = ""
	a.Dependencies = nil
	b.Binary = ""
	b.InstallCommand = ""
	b.Dependencies = nil
	return sameMCPServer(a, b)
}

// mcpSameExceptTransportURLCommandBinaryInstallCommand reports whether two
// MCP servers are the same except for Transport, URL, Command, Binary,
// InstallCommand, and Dependencies. Used for the HTTP→stdio migration of
// pandorx, where the transport itself is the change being migrated.
func mcpSameExceptTransportURLCommandBinaryInstallCommand(a, b governance.MCPServer) bool {
	a.Transport = ""
	a.URL = ""
	a.Command = nil
	a.Binary = ""
	a.InstallCommand = ""
	a.Dependencies = nil
	b.Transport = ""
	b.URL = ""
	b.Command = nil
	b.Binary = ""
	b.InstallCommand = ""
	b.Dependencies = nil
	return sameMCPServer(a, b)
}

// migrateLegacySkills corrige las skills que pandorx publicó antes de agregar
// el campo Path o las recetas de instalación global en ~/.agents/skills. Solo
// toca skills existentes cuando la entrada actual coincide con el builtin en
// sus campos de identidad/autoría (ID, Version, Description, Source,
// Recommended) pero le falta Path, Dependencies o tiene un comando install
// viejo. Las skills que la persona curó se dejan intactas.
func (s *Service) migrateLegacySkills(ctx context.Context, existing []governance.Skill) error {
	byID := make(map[string]governance.Skill, len(existing))
	for _, skill := range existing {
		byID[skill.ID] = skill
	}

	for _, builtin := range governance.BuiltinSkills() {
		current, ok := byID[builtin.ID]
		if !ok {
			continue
		}
		migrate := !sameSkill(current, builtin) && skillSameExceptProvisioning(current, builtin)
		if builtin.ID == "rtk" {
			migrate = legacyRTKSkill(current, builtin)
		}
		if migrate {
			if err := s.repository.UpdateSkill(ctx, builtin); err != nil {
				return fmt.Errorf("migrate legacy skill %q: %w", builtin.ID, err)
			}
		}
	}
	return nil
}

// legacyRTKSkill recognizes the unchanged entry shipped before rtk was embedded.
func legacyRTKSkill(current, builtin governance.Skill) bool {
	builtin.Source = "local:~/.agents/skills/rtk"
	return sameSkill(current, builtin)
}

// skillSameExceptProvisioning reports whether two skills are the same except
// for their Path, Dependencies, and ProviderMetadata["install"] fields. Used to
// decide whether a legacy skill entry is still the one pandorx published (and
// can be migrated) or one the person edited (and must be left alone).
func skillSameExceptProvisioning(a, b governance.Skill) bool {
	a.Path = ""
	a.Dependencies = nil
	b.Path = ""
	b.Dependencies = nil
	a.ProviderMetadata = copyWithoutInstall(a.ProviderMetadata)
	b.ProviderMetadata = copyWithoutInstall(b.ProviderMetadata)
	return sameSkill(a, b)
}

func copyWithoutInstall(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		if k == "install" {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// sameSkill says whether two records are the same record.
func sameSkill(a, b governance.Skill) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	if err != nil {
		return false
	}
	return bytes.Equal(left, right)
}

// SeedBuiltinSkills installs the skills pandorx offers into the catalog.
//
// The skills are a menu too: each one says in a line what it is for, and the
// person installs the ones that belong to the work they do.
//
// The seed is purely additive here as well: it does not touch what it holds.
func (s *Service) SeedBuiltinSkills(ctx context.Context) (SeedResult, error) {
	existing, err := s.repository.ListSkills(ctx)
	if err != nil {
		return SeedResult{}, fmt.Errorf("seed builtin skills: list the skills: %w", err)
	}
	held := make(map[string]bool, len(existing))
	for _, skill := range existing {
		held[skill.ID] = true
	}

	// Corrige las skills que pandorx publicó antes de agregar el campo Path
	// (WU1 del tool-provisioner). Solo toca skills existentes con Path vacío
	// cuando el builtin tiene Path definido. Las skills que la persona editó
	// (Path distinto, Source distinto, etc.) se dejan intactas.
	if err := s.migrateLegacySkills(ctx, existing); err != nil {
		return SeedResult{}, fmt.Errorf("seed builtin skills: %w", err)
	}

	retired := []string{}
	byID := map[string]governance.Skill{}
	for _, skill := range existing {
		byID[skill.ID] = skill
	}
	for _, skill := range governance.RetiredSkills() {
		current, ok := byID[skill.ID]
		if !ok {
			continue
		}
		if !sameSkill(current, skill) {
			// The person edited it: it is hers now.
			continue
		}
		if err := s.repository.DeleteSkill(ctx, skill.ID); err != nil {
			continue
		}
		retired = append(retired, skill.ID)
	}

	skills := governance.BuiltinSkills()
	byID = make(map[string]governance.Skill, len(skills))
	ids := make([]string, 0, len(skills))
	for _, skill := range skills {
		byID[skill.ID] = skill
		ids = append(ids, skill.ID)
	}
	result, err := s.seed(ctx, "skills", ids, held, func(ctx context.Context, id string) error {
		return s.repository.RegisterSkill(ctx, byID[id])
	})
	if err != nil {
		return SeedResult{}, err
	}
	result.Retired = retired
	return result, nil
}

// seed installs the capabilities the catalog does not hold yet.
func (s *Service) seed(
	ctx context.Context,
	what string,
	ids []string,
	held map[string]bool,
	install func(context.Context, string) error,
) (SeedResult, error) {
	result := SeedResult{Seeded: []string{}, Skipped: []string{}}
	for _, id := range ids {
		if held[id] {
			result.Skipped = append(result.Skipped, id)
			continue
		}
		if err := install(ctx, id); err != nil {
			return SeedResult{}, fmt.Errorf("seed builtin %s: register %q: %w", what, id, err)
		}
		result.Seeded = append(result.Seeded, id)
	}
	return result, nil
}
