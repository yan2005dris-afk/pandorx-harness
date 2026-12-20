package lineage

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// SchemaProfile is the JSON/YAML schema identifier of a domain profile.
const SchemaProfile = "pandorx.profile/v1"

// profileNameRE bounds profile names to a directory-safe slug.
var profileNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Profile is a declarative bundle of best practices, review lenses and
// verification commands the harness applies according to the kind of
// project. It is pure data: loading it from disk or from the binary is an
// adapter's job.
//
// In the foundation release a profile is only loaded, validated and
// selected; it does not yet change how a run behaves.
type Profile struct {
	Schema      string `yaml:"schema" json:"schema"`
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`

	// Detect says when the profile applies to a workspace.
	Detect ProfileDetect `yaml:"detect,omitempty" json:"detect,omitempty"`

	// Roles holds per-role guidance, keyed by role name.
	Roles map[string]RoleProfile `yaml:"roles,omitempty" json:"roles,omitempty"`

	// Verify are named verification commands.
	Verify []VerifyCommand `yaml:"verify,omitempty" json:"verify,omitempty"`

	// Knowledge lists technologies whose docs are relevant to the profile.
	Knowledge []string `yaml:"knowledge,omitempty" json:"knowledge,omitempty"`

	// Guidelines maps a guideline name to its Markdown content. It is
	// filled by the loader, never read from profile.yaml.
	Guidelines map[string]string `yaml:"-" json:"guidelines,omitempty"`
}

// ProfileDetect is an any-of match: the profile applies when at least one
// inspection signal or one dependency matches.
type ProfileDetect struct {
	Signals      []string `yaml:"signals,omitempty" json:"signals,omitempty"`
	Dependencies []string `yaml:"dependencies,omitempty" json:"dependencies,omitempty"`
}

// RoleProfile is the guidance a profile gives one role. Guidelines are names
// of files under the profile's guidelines directory (without extension).
type RoleProfile struct {
	Guidelines []string `yaml:"guidelines,omitempty" json:"guidelines,omitempty"`
	Lenses     []string `yaml:"lenses,omitempty" json:"lenses,omitempty"`
}

// VerifyCommand is a named command that verifies the work.
type VerifyCommand struct {
	Name    string `yaml:"name" json:"name"`
	Command string `yaml:"command" json:"command"`
}

// profileRoles are the roles a profile may address.
var profileRoles = map[string]bool{
	"orchestrator": true, "planner": true, "implementer": true, "reviewer": true,
}

// Validate enforces the profile invariants: known schema, slug name, known
// roles and lenses, lenses only on the reviewer, resolvable guidelines and
// well-formed verify commands.
func (p Profile) Validate() error {
	if p.Schema != SchemaProfile {
		return fmt.Errorf("profile %q: schema must be %q, got %q", p.Name, SchemaProfile, p.Schema)
	}
	if !profileNameRE.MatchString(p.Name) {
		return fmt.Errorf("profile: name %q must be a lowercase slug", p.Name)
	}
	for _, s := range p.Detect.Signals {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("profile %q: empty detect signal", p.Name)
		}
	}
	for _, d := range p.Detect.Dependencies {
		if strings.TrimSpace(d) == "" {
			return fmt.Errorf("profile %q: empty detect dependency", p.Name)
		}
	}
	roles := make([]string, 0, len(p.Roles))
	for r := range p.Roles {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	for _, role := range roles {
		if !profileRoles[role] {
			return fmt.Errorf("profile %q: unknown role %q", p.Name, role)
		}
		rp := p.Roles[role]
		if len(rp.Lenses) > 0 && role != "reviewer" {
			return fmt.Errorf("profile %q: lenses are only valid on the reviewer role, not %q", p.Name, role)
		}
		for _, l := range rp.Lenses {
			if !Lens(l).Valid() {
				return fmt.Errorf("profile %q: unknown lens %q", p.Name, l)
			}
		}
		for _, g := range rp.Guidelines {
			if _, ok := p.Guidelines[g]; !ok {
				return fmt.Errorf("profile %q: role %q references missing guideline %q", p.Name, role, g)
			}
		}
	}
	seen := map[string]bool{}
	for _, v := range p.Verify {
		if strings.TrimSpace(v.Name) == "" || strings.TrimSpace(v.Command) == "" {
			return fmt.Errorf("profile %q: verify entries need name and command", p.Name)
		}
		if seen[v.Name] {
			return fmt.Errorf("profile %q: duplicate verify name %q", p.Name, v.Name)
		}
		seen[v.Name] = true
	}
	return nil
}

// Matches reports whether the profile applies to a workspace described by
// its inspection signals and dependency names. A profile without detect
// rules never matches automatically.
func (p Profile) Matches(signals, dependencies []string) bool {
	for _, want := range p.Detect.Signals {
		for _, got := range signals {
			if got == want {
				return true
			}
		}
	}
	for _, want := range p.Detect.Dependencies {
		for _, got := range dependencies {
			if got == want {
				return true
			}
		}
	}
	return false
}
