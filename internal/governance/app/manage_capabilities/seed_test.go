package manage_capabilities_test

import (
	"context"
	"errors"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func newSeedService(t *testing.T) (*manage_capabilities.Service, *manage_capabilities.MemoryRepository) {
	t.Helper()
	repository := manage_capabilities.NewMemoryRepository()
	service, err := manage_capabilities.NewService(repository)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return service, repository
}

func TestSeedBuiltinRolesInstallsTheShippedRoles(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	result, err := service.SeedBuiltinRoles(ctx)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	want := []string{"orchestrator", "implementer", "reviewer"}
	if len(result.Seeded) != len(want) {
		t.Fatalf("seeded %v, want %v", result.Seeded, want)
	}
	for i, id := range want {
		if result.Seeded[i] != id {
			t.Errorf("seeded[%d] = %q, want %q", i, result.Seeded[i], id)
		}
	}
	if len(result.Skipped) != 0 {
		t.Errorf("skipped %v, want nothing", result.Skipped)
	}

	profiles, err := service.ListAgentProfiles(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(profiles) != len(want) {
		t.Fatalf("the catalog holds %d roles, want %d", len(profiles), len(want))
	}
}

func TestSeedBuiltinRolesIsIdempotent(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	if _, err := service.SeedBuiltinRoles(ctx); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	result, err := service.SeedBuiltinRoles(ctx)
	if err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if len(result.Seeded) != 0 {
		t.Errorf("the second seed seeded %v, want nothing", result.Seeded)
	}
	if len(result.Skipped) != 3 {
		t.Errorf("the second seed skipped %v, want the three roles", result.Skipped)
	}
}

func TestSeedBuiltinRolesNeverOverwritesACuratedRole(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	curated := governance.AgentProfile{
		ID:          "implementer",
		Version:     "2.0.0",
		Description: "The model this project wants",
		Provider:    "antigravity",
		Model:       "gemini-2.5-pro",
	}
	if err := service.RegisterAgentProfile(ctx, curated); err != nil {
		t.Fatalf("register the curated role: %v", err)
	}

	result, err := service.SeedBuiltinRoles(ctx)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if len(result.Seeded) != 2 {
		t.Errorf("seeded %v, want the two roles that were absent", result.Seeded)
	}
	if len(result.Skipped) != 1 || result.Skipped[0] != "implementer" {
		t.Errorf("skipped %v, want the curated role", result.Skipped)
	}

	profile, err := service.GetAgentProfile(ctx, "implementer")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if profile.Model != curated.Model || profile.Provider != curated.Provider || profile.Version != curated.Version {
		t.Errorf("the curated role became %+v, want %+v", profile, curated)
	}
}

// TestRetireMCPServersSeedsNothing: Pandorx ships no MCP servers; an empty
// catalog stays empty.
func TestRetireMCPServersSeedsNothing(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()
	result, err := service.RetireMCPServers(ctx)
	if err != nil {
		t.Fatalf("retire: %v", err)
	}
	if len(result.Seeded) != 0 || len(result.Retired) != 0 {
		t.Fatalf("result = %+v, want nothing seeded or retired", result)
	}
	servers, err := service.ListMCPServers(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(servers) != 0 {
		t.Fatalf("the catalog holds %v, want nothing", servers)
	}
}

func TestRetireMCPServersIsIdempotent(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()
	for _, server := range governance.RetiredMCPServers() {
		if server.ID == "pandorx" {
			_ = service.RegisterMCPServer(ctx, server)
			break
		}
	}
	first, err := service.RetireMCPServers(ctx)
	if err != nil || len(first.Retired) != 1 {
		t.Fatalf("first retire = %+v, %v; want pandorx retired", first, err)
	}
	second, err := service.RetireMCPServers(ctx)
	if err != nil || len(second.Retired) != 0 {
		t.Fatalf("second retire = %+v, %v; want nothing", second, err)
	}
}

func TestSeedRetiresEveryShippedHistoricalVariant(t *testing.T) {
	for _, variant := range governance.RetiredMCPServers() {
		t.Run(variant.ID, func(t *testing.T) {
			service, _ := newSeedService(t)
			ctx := context.Background()
			if err := service.RegisterMCPServer(ctx, variant); err != nil {
				t.Fatalf("register historical variant: %v", err)
			}
			first, err := service.RetireMCPServers(ctx)
			if err != nil || len(first.Retired) != 1 || first.Retired[0] != variant.ID {
				t.Fatalf("first seed = %+v, %v; want %q retired", first, err, variant.ID)
			}
		})
	}
}

type deleteMCPErrorRepository struct {
	manage_capabilities.Repository
	err error
}

func (r deleteMCPErrorRepository) DeleteMCPServer(context.Context, string) error { return r.err }

func TestSeedPropagatesUnexpectedMCPDeleteError(t *testing.T) {
	ctx := context.Background()
	backing := manage_capabilities.NewMemoryRepository()
	if err := backing.RegisterMCPServer(ctx, governance.RetiredMCPServers()[0]); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("catalog unavailable")
	service, _ := manage_capabilities.NewService(deleteMCPErrorRepository{Repository: backing, err: failure})
	if _, err := service.RetireMCPServers(ctx); !errors.Is(err, failure) {
		t.Fatalf("seed error = %v, want wrapped %v", err, failure)
	}
}

func containsID(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func registerRetiredMCPServers(t *testing.T, ctx context.Context, service *manage_capabilities.Service) map[string]bool {
	t.Helper()
	registered := map[string]bool{}
	for _, server := range governance.RetiredMCPServers() {
		if registered[server.ID] {
			continue
		}
		if err := service.RegisterMCPServer(ctx, server); err != nil {
			t.Fatalf("register retired server %q: %v", server.ID, err)
		}
		registered[server.ID] = true
	}
	return registered
}

func TestRetireMCPServersNeverOverwritesACuratedServer(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	curated := governance.MCPServer{
		ID:          "context7",
		Version:     "9.9.9",
		Description: "The server this machine wants",
		Transport:   governance.MCPTransportHTTP,
		URL:         "https://example.test/mcp",
	}
	if err := service.RegisterMCPServer(ctx, curated); err != nil {
		t.Fatalf("register the curated server: %v", err)
	}

	result, err := service.RetireMCPServers(ctx)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if len(result.Seeded) != 0 || len(result.Retired) != 0 {
		t.Errorf("result = %+v, want nothing seeded or retired", result)
	}
	if len(result.Skipped) != 0 {
		t.Errorf("skipped %v, want no builtin collision", result.Skipped)
	}

	server, err := service.GetMCPServer(ctx, "context7")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if server.Version != curated.Version || server.URL != curated.URL {
		t.Errorf("the curated server became %+v, want %+v", server, curated)
	}
}

// TestTheSeedOfTheRolesBringsTheSkillsTheyNeed pins the order of the seed.
//
// A role declares the skills it brings, and a role cannot point at a skill the
// catalog does not hold. The roles are seeded before the screen of the skills
// is opened, and from the command line there is no screen at all: the seed of
// the roles has to bring what the roles need.
func TestTheSeedOfTheRolesBringsTheSkillsTheyNeed(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	if _, err := service.SeedBuiltinRoles(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}

	for _, id := range governance.SkillsOfRoles(governance.BuiltinRoles()) {
		if _, err := service.GetSkill(ctx, id); err != nil {
			t.Errorf("the skill %q the roles bring is not in the catalog: %v", id, err)
		}
	}
}

// TestTheSeedOfTheRolesLeavesACuratedSkillAlone pins that bringing the skills
// of the roles does not replace the curation of the person.
func TestTheSeedOfTheRolesLeavesACuratedSkillAlone(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	curated := governance.Skill{
		ID:          "impeccable",
		Version:     "9.9.9",
		Description: "The version this machine wants.",
	}
	if err := service.RegisterSkill(ctx, curated); err != nil {
		t.Fatalf("register the curated skill: %v", err)
	}

	if _, err := service.SeedBuiltinRoles(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}

	skill, err := service.GetSkill(ctx, "impeccable")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if skill.Version != curated.Version {
		t.Errorf("the curated skill became %+v, want %+v", skill, curated)
	}
}

// TestTheShippedSkillsSayWhichOnesAreRecommended pins the recommendation of
// the skills.
func TestTheShippedSkillsSayWhichOnesAreRecommended(t *testing.T) {
	want := map[string]bool{
		"impeccable":       true,
		"better-ui":        true,
		"rtk":              true,
		"pandorx":          true,
		"pandorx:delegate": true,
		"pandorx:status":   true,
		"pandorx:search":   true,
		"pandorx:sync":     true,
		"pandorx:init":     true,
	}
	skills := governance.BuiltinSkills()
	if len(skills) != len(want) {
		t.Fatalf("the menu offers %d skills, want %d", len(skills), len(want))
	}
	for _, skill := range skills {
		expected, ok := want[skill.ID]
		if !ok {
			t.Errorf("the skill %q is not in the menu the test knows", skill.ID)
			continue
		}
		if skill.Recommended != expected {
			t.Errorf("the skill %q is recommended=%v, want %v", skill.ID, skill.Recommended, expected)
		}
	}
}

// TestTheSeedLeavesTheServerTheCatalogAlreadyHoldsAsItIs pins the seed's
// contract: a capability the catalog holds is the curation, untouched.
func TestTheSeedLeavesTheServerTheCatalogAlreadyHoldsAsItIs(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	curated := governance.MCPServer{
		ID:          "pandorx",
		Version:     "9.9.9",
		Description: "The server this machine wants",
		Transport:   governance.MCPTransportStdio,
		Command:     []string{"custom-pandorx"},
	}
	if err := service.RegisterMCPServer(ctx, curated); err != nil {
		t.Fatalf("register the curated server: %v", err)
	}

	if _, err := service.RetireMCPServers(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}

	server, err := service.GetMCPServer(ctx, "pandorx")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if server.Recommended {
		t.Error("the seed wrote the recommendation over the server the catalog already held")
	}
	if server.Version != curated.Version || server.URL != curated.URL ||
		server.Description != curated.Description || server.Transport != curated.Transport {
		t.Errorf("the curated server became %+v, want %+v", server, curated)
	}
}

// TestTheSeedLeavesTheSkillTheCatalogAlreadyHoldsAsItIs pins the same
// contract for the skills.
func TestTheSeedLeavesTheSkillTheCatalogAlreadyHoldsAsItIs(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	curated := governance.Skill{
		ID:          "impeccable",
		Version:     "9.9.9",
		Description: "The skill this machine wants",
	}
	if err := service.RegisterSkill(ctx, curated); err != nil {
		t.Fatalf("register the curated skill: %v", err)
	}

	if _, err := service.SeedBuiltinSkills(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}

	skill, err := service.GetSkill(ctx, "impeccable")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if skill.Recommended {
		t.Error("the seed wrote the recommendation over the skill the catalog already held")
	}
	if skill.Version != curated.Version || skill.Description != curated.Description {
		t.Errorf("the curated skill became %+v, want %+v", skill, curated)
	}
}

// TestTheSeedChangesNothingTheSecondTime pins that the seed is additive.
func TestTheSeedChangesNothingTheSecondTime(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	// A server the person holds (an external one) must come out of two runs as it went in.
	if err := service.RegisterMCPServer(ctx, governance.MCPServer{ID: "context7", Version: "1.2.3",
		Description: "The docs server this machine uses", Transport: governance.MCPTransportHTTP,
		URL: "https://example.test/mcp"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := service.RetireMCPServers(ctx); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	first, err := service.GetMCPServer(ctx, "context7")
	if err != nil {
		t.Fatalf("get: %v", err)
	}

	result, err := service.RetireMCPServers(ctx)
	if err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if len(result.Seeded) != 0 {
		t.Errorf("the second seed seeded %v, want nothing", result.Seeded)
	}

	second, err := service.GetMCPServer(ctx, "context7")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if second.Version != first.Version || second.URL != first.URL ||
		second.Description != first.Description || second.Recommended != first.Recommended {
		t.Errorf("the server changed with the second seed: %+v, want %+v", second, first)
	}
}

func TestSeedBuiltinSkillsInstallsTheShippedSkills(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	result, err := service.SeedBuiltinSkills(ctx)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	want := len(governance.BuiltinSkills())
	if len(result.Seeded) != want {
		t.Fatalf("seeded %v, want %d skills", result.Seeded, want)
	}
	if len(result.Skipped) != 0 {
		t.Errorf("skipped %v, want nothing", result.Skipped)
	}

	skills, err := service.ListSkills(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(skills) != want {
		t.Fatalf("the catalog holds %d skills, want %d", len(skills), want)
	}
}

func TestSeedBuiltinSkillsIsIdempotent(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	if _, err := service.SeedBuiltinSkills(ctx); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	result, err := service.SeedBuiltinSkills(ctx)
	if err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if len(result.Seeded) != 0 {
		t.Errorf("the second seed seeded %v, want nothing", result.Seeded)
	}
	if len(result.Skipped) != len(governance.BuiltinSkills()) {
		t.Errorf("the second seed skipped %v, want every skill", result.Skipped)
	}
}

func TestSeedBuiltinSkillsNeverOverwritesACuratedSkill(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	curated := governance.Skill{
		ID:          "impeccable",
		Version:     "9.9.9",
		Description: "The skill this machine wants",
	}
	if err := service.RegisterSkill(ctx, curated); err != nil {
		t.Fatalf("register the curated skill: %v", err)
	}

	result, err := service.SeedBuiltinSkills(ctx)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if len(result.Seeded) != len(governance.BuiltinSkills())-1 {
		t.Errorf("seeded %v, want the skills that were absent", result.Seeded)
	}
	if len(result.Skipped) != 1 || result.Skipped[0] != "impeccable" {
		t.Errorf("skipped %v, want the curated skill", result.Skipped)
	}

	skill, err := service.GetSkill(ctx, "impeccable")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if skill.Version != curated.Version || skill.Description != curated.Description {
		t.Errorf("the curated skill became %+v, want %+v", skill, curated)
	}
}

// TestTheSeedRetiresWhatPandorxOfferedAndNobodyTouched pins the retirement.
//
// The seed is additive, so taking a capability out of the menu does not take
// it out of the catalog of the machines that already have it. The retirement
// is what does: a capability pandorx seeded and that the person never
// touched is taken out of the catalog.
func TestTheSeedRetiresWhatPandorxOfferedAndNobodyTouched(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	wantRetired := registerRetiredMCPServers(t, ctx, service)

	result, err := service.RetireMCPServers(ctx)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if len(result.Retired) != len(wantRetired) {
		t.Fatalf("the seed retired %v, want each prior offer once", result.Retired)
	}
	seen := map[string]bool{}
	for _, id := range result.Retired {
		if !wantRetired[id] || seen[id] {
			t.Errorf("the seed retired unexpected server %q", id)
		}
		seen[id] = true
		if _, err := service.GetMCPServer(ctx, id); err == nil {
			t.Errorf("the server %q is still in the catalog", id)
		}
	}
	for id := range wantRetired {
		if !seen[id] {
			t.Errorf("the seed did not retire %q", id)
		}
	}
}

// TestTheSeedKeepsWhatThePersonEdited pins that the retirement is not a
// deletion: a capability the person changed is hers, and it stays.
func TestTheSeedKeepsWhatThePersonEdited(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	edited := governance.RetiredMCPServers()[0]
	edited.Version = "9.9.9"
	if err := service.RegisterMCPServer(ctx, edited); err != nil {
		t.Fatalf("register the curated server: %v", err)
	}

	result, err := service.RetireMCPServers(ctx)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if len(result.Retired) != 0 {
		t.Errorf("the seed retired %v, want nothing: the person edited it", result.Retired)
	}
	if _, err := service.GetMCPServer(ctx, edited.ID); err != nil {
		t.Errorf("the curated server left the catalog: %v", err)
	}
}

// TestTheSeedKeepsWhatARoleReferences pins that a capability a role
// references is not retired: the role would break, so it stays.
func TestTheSeedKeepsWhatARoleReferences(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	registerRetiredMCPServers(t, ctx, service)
	role := governance.AgentProfile{
		ID:           "researcher",
		Version:      "1.0.0",
		MCPServerIDs: []string{"deepwiki"},
	}
	if err := service.RegisterAgentProfile(ctx, role); err != nil {
		t.Fatalf("register the role: %v", err)
	}

	result, err := service.RetireMCPServers(ctx)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if containsID(result.Retired, "deepwiki") {
		t.Errorf("the seed retired %v, despite a role reference to deepwiki", result.Retired)
	}
	if _, err := service.GetMCPServer(ctx, "deepwiki"); err != nil {
		t.Errorf("the server left the catalog: %v", err)
	}
}

// TestTheSeedIsIdempotentAboutTheRetirement pins that the retirement happens
// once: the second seed finds nothing to retire.
func TestTheSeedIsIdempotentAboutTheRetirement(t *testing.T) {
	service, _ := newSeedService(t)
	ctx := context.Background()

	registerRetiredMCPServers(t, ctx, service)
	if _, err := service.RetireMCPServers(ctx); err != nil {
		t.Fatalf("the first seed: %v", err)
	}

	result, err := service.RetireMCPServers(ctx)
	if err != nil {
		t.Fatalf("the second seed: %v", err)
	}
	if len(result.Retired) != 0 {
		t.Errorf("the second seed retired %v, want nothing", result.Retired)
	}
}

func TestSeedBuiltinSkillsMigratesOnlyUnmodifiedRTK(t *testing.T) {
	var builtin governance.Skill
	for _, skill := range governance.BuiltinSkills() {
		if skill.ID == "rtk" {
			builtin = skill
			break
		}
	}
	legacy := builtin
	legacy.Source = "local:~/.agents/skills/rtk"
	for _, tc := range []struct {
		name       string
		source     string
		path       string
		wantSource string
	}{
		{"legacy default", legacy.Source, legacy.Path, "builtin:rtk"},
		{"custom legacy path", legacy.Source, "/custom/SKILL.md", legacy.Source},
		{"custom builtin path", "builtin:rtk", "/custom/SKILL.md", "builtin:rtk"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			service, _ := newSeedService(t)
			current := legacy
			current.Source = tc.source
			current.Path = tc.path
			if err := service.RegisterSkill(ctx, current); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := service.SeedBuiltinSkills(ctx); err != nil {
					t.Fatal(err)
				}
				got, err := service.GetSkill(ctx, "rtk")
				if err != nil || got.Source != tc.wantSource || got.Path != tc.path {
					t.Fatalf("seeded skill: %+v, %v", got, err)
				}
			}
		})
	}
}
