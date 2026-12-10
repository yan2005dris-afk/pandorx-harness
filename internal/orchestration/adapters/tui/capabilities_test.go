package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/provisioner"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// stubCapabilities is the catalog of the MCP servers and the skills, as the
// screens read it.
type stubCapabilities struct {
	servers []governance.MCPServer
	skills  []governance.Skill
	seeds   int
	err     error
}

func (c *stubCapabilities) ListMCPServers(_ context.Context) ([]governance.MCPServer, error) {
	return c.servers, c.err
}

func (c *stubCapabilities) SeedMCPServers(_ context.Context) error {
	c.seeds++
	return c.err
}

func (c *stubCapabilities) ListSkills(_ context.Context) ([]governance.Skill, error) {
	return c.skills, c.err
}

func (c *stubCapabilities) SeedSkills(_ context.Context) error {
	c.seeds++
	return c.err
}

// capServers contains a user-configured MCP server from the global catalog.
func capServers() []governance.MCPServer {
	return []governance.MCPServer{
		{
			ID:          "docs-server",
			Version:     "1.0.0",
			Description: "Documentation search for the project.",
			Recommended: true,
		},
	}
}

func legacyCapServers() []governance.MCPServer {
	return capServers()
}

// capSkills are the skills the screen shows.
func capSkills() []governance.Skill {
	return []governance.Skill{
		{
			ID:          "impeccable",
			Version:     "4.1.1",
			Description: "The whole frontend design workflow.",
		},
		{
			ID:          "better-ui",
			Version:     "1.10.2",
			Description: "The fine polish.",
		},
		{
			ID:          "rtk",
			Version:     "1.0",
			Description: "The proxy that cuts the output of the shell.",
		},
	}
}

// capRoles are the roles the screen groups the skills by.
func capRoles() []governance.AgentProfile {
	return []governance.AgentProfile{
		{
			ID:       "implementer",
			Version:  "1.0.0",
			SkillIDs: []string{"impeccable"},
		},
		{
			ID:       "reviewer",
			Version:  "1.0.0",
			SkillIDs: []string{"better-ui"},
		},
	}
}

// capKey presses a key on the setup.
func capKey(m Model, k tea.KeyMsg) Model {
	up, _ := m.Update(k)
	return up.(Model)
}

// capMCPScreen builds the setup with the screen of the MCP servers loaded.
func capMCPScreen(t *testing.T, caps *stubCapabilities) Model {
	t.Helper()
	m := New(nil)
	m.Capabilities = caps
	m.Screen = ScreenMCPServers
	m.Previous = ScreenConfigurations
	up, _ := m.Update(m.mcpServersCmd()())
	return up.(Model)
}

// capSkillsScreen builds the setup with the screen of the skills loaded.
func capSkillsScreen(t *testing.T, caps *stubCapabilities) Model {
	t.Helper()
	m := New(nil)
	m.Capabilities = caps
	m.Screen = ScreenSkills
	m.Previous = ScreenMCPServers
	up, _ := m.Update(m.skillsCmd()())
	return up.(Model)
}

// TestTheMCPServersScreenOffersOnlyTheBuiltinServer ensures legacy external
// catalog entries are not exposed by setup.
func TestTheMCPServersScreenShowsTheConfiguredServer(t *testing.T) {
	m := capMCPScreen(t, &stubCapabilities{servers: legacyCapServers()})
	view := m.View()
	if !strings.Contains(view, "docs-server") || !strings.Contains(view, "Documentation search for the project.") {
		t.Fatalf("the screen lost a configured server:\n%s", view)
	}
}

func TestTheMCPServersScreenShowsExternalCatalogServers(t *testing.T) {
	servers := append(capServers(), governance.MCPServer{ID: "dbhub", Version: "1.0.0", Description: "Database access."})
	m := capMCPScreen(t, &stubCapabilities{servers: servers})
	view := m.View()
	for _, id := range []string{"docs-server", "dbhub"} {
		if !strings.Contains(view, id) {
			t.Errorf("the screen filtered configured MCP server %q:\n%s", id, view)
		}
	}
}

// TestTheMCPServersScreenSaysWhichOnesAreRecommended pins the mark of the
// recommended ones: it is the only thing that tells the person where to
// start.
func TestTheMCPServersScreenSaysWhichOnesAreRecommended(t *testing.T) {
	m := capMCPScreen(t, &stubCapabilities{servers: legacyCapServers()})
	view := m.View()
	for _, want := range []string{"docs-server  recomendado"} {
		if !strings.Contains(view, want) {
			t.Errorf("the screen does not mark %q as recommended:\n%s", want, view)
		}
	}
}

// TestTheRecommendationComesFromTheCatalog pins the catalog's recommendation flags.
func TestTheRecommendationComesFromTheCatalog(t *testing.T) {
	servers := []governance.MCPServer{
		{ID: "docs-server", Version: "1.0.0"},
		{ID: "dbhub", Version: "1.0.0", Recommended: true},
	}
	m := capMCPScreen(t, &stubCapabilities{servers: servers})

	view := m.View()
	if !strings.Contains(view, "dbhub  recomendado") || strings.Contains(view, "docs-server  recomendado") {
		t.Errorf("the screen did not use the catalog's recommendation flags:\n%s", view)
	}
	if len(m.MCPServers.Servers) != 2 || !m.MCPServers.Checklist.Selected["dbhub"] || m.MCPServers.Checklist.Selected["docs-server"] {
		t.Errorf("the checklist does not match the catalog: servers=%v selected=%v", m.MCPServers.Servers, m.MCPServers.Checklist.Selected)
	}
}

// TestTheRecommendedMCPServersStartChosen pins the checklist default from the
// catalog's recommendation flags.
func TestTheRecommendedMCPServersStartChosen(t *testing.T) {
	m := capMCPScreen(t, &stubCapabilities{servers: legacyCapServers()})
	if !m.MCPServers.Checklist.Selected["docs-server"] {
		t.Errorf("the catalog-recommended server was not chosen: %v", m.MCPServers.Checklist.Selected)
	}
}

// TestTheConfirmBeforeTheServersArriveDoesNotLeaveTheScreen pins the order
// the person can press things in: a confirm that arrives while the catalog
// is still reading waits for the list, and the screen continues when the
// list is there.
func TestTheConfirmBeforeTheServersArriveDoesNotLeaveTheScreen(t *testing.T) {
	m := New(nil)
	m.Catalog = &stubCatalog{}
	m.Capabilities = &stubCapabilities{servers: capServers()}
	m.Screen = ScreenConfigurations
	m.Previous = ScreenDetection

	// The person leaves the configurations: the catalog starts to answer.
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenMCPServers {
		t.Fatalf("the screen is %q, want the servers", m.Screen)
	}

	// The person confirms before the list arrives.
	m = capKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.Screen != ScreenMCPServers {
		t.Fatalf("the screen is %q, want the servers while the list is coming", m.Screen)
	}
	if len(m.MCPServers.Servers) != 0 {
		t.Errorf("the screen holds %d servers, want none while the list is coming", len(m.MCPServers.Servers))
	}

	// The list arrives late: the screen continues and nothing is lost.
	up, _ = m.Update(cmd())
	m = up.(Model)
	if m.Screen != ScreenSkills {
		t.Fatalf("the screen is %q, want the skills once the list arrived", m.Screen)
	}
	if len(m.MCPServers.Servers) == 0 {
		t.Error("the list of the servers was dropped")
	}
	if len(m.SelectedMCPServers()) == 0 {
		t.Error("the choice of the servers did not travel with the model")
	}
}

// TestTheConfirmBeforeTheSkillsArriveDoesNotLeaveTheScreen pins the same
// order in the screen of the skills: the confirm waits for the list.
func TestTheConfirmBeforeTheSkillsArriveDoesNotLeaveTheScreen(t *testing.T) {
	m := New(nil)
	m.Capabilities = &stubCapabilities{servers: capServers(), skills: capSkills()}
	m.Screen = ScreenMCPServers
	m.Previous = ScreenConfigurations

	// The servers are there and the person confirms: the skills start to
	// be read.
	up, cmd := m.Update(mcpServersMsg{servers: capServers()})
	m = up.(Model)
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenSkills {
		t.Fatalf("the screen is %q, want the skills", m.Screen)
	}

	// The person confirms before the list arrives.
	m = capKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.Screen != ScreenSkills {
		t.Fatalf("the screen is %q, want the skills while the list is coming", m.Screen)
	}
	if len(m.Skills.Skills) != 0 {
		t.Errorf("the screen holds %d skills, want none while the list is coming", len(m.Skills.Skills))
	}

	// The list arrives late: the screen continues and nothing is lost.
	up, _ = m.Update(cmd())
	m = up.(Model)
	if m.Screen != ScreenApplying {
		t.Fatalf("the screen is %q, want applying once the list arrived", m.Screen)
	}
	if len(m.Skills.Skills) == 0 {
		t.Error("the list of the skills was dropped")
	}
	if len(m.SelectedSkills()) == 0 {
		t.Error("the choice of the skills did not travel with the model")
	}
}

// TestTheServersThatArriveLateStayWithTheirScreen pins that a list that
// arrives after the person left the screen keeps its own screen: it does
// not land in the screen she is on, and it is not lost.
func TestTheServersThatArriveLateStayWithTheirScreen(t *testing.T) {
	m := New(nil)
	m.Capabilities = &stubCapabilities{servers: capServers(), skills: capSkills()}
	m.Screen = ScreenSkills
	m.Previous = ScreenMCPServers

	// The servers arrive when the person is already on the skills.
	up, _ := m.Update(mcpServersMsg{servers: capServers()})
	m = up.(Model)

	if m.Screen != ScreenSkills {
		t.Fatalf("the screen is %q, want the skills", m.Screen)
	}
	if len(m.Skills.Skills) != 0 {
		t.Errorf("the screen of the skills holds %d skills, want none", len(m.Skills.Skills))
	}
	if len(m.MCPServers.Servers) == 0 {
		t.Error("the list of the servers was lost when it arrived late")
	}
}

// TestTheSkillsThatArriveLateStayWithTheirScreen pins the same for the
// skills: a list that arrives late is not handled by another screen.
func TestTheSkillsThatArriveLateStayWithTheirScreen(t *testing.T) {
	m := New(nil)
	m.Capabilities = &stubCapabilities{servers: capServers(), skills: capSkills()}
	m.Screen = ScreenSkills
	m.Skills.Loaded = true
	m.Previous = ScreenMCPServers

	// The skills arrive when the person has not left the skills screen.
	up, _ := m.Update(skillsMsg{skills: capSkills()})
	m = up.(Model)

	if m.Screen != ScreenSkills {
		t.Fatalf("the screen is %q, want the skills", m.Screen)
	}
	if len(m.Skills.Skills) == 0 {
		t.Error("the list of the skills was lost when it arrived late")
	}
}

// TestTheChoiceSurvivesAListThatArrivesAgain pins that the choice of the
// person is not taken away by an answer that comes twice.
func TestTheChoiceSurvivesAListThatArrivesAgain(t *testing.T) {
	m := New(nil)
	m.Capabilities = &stubCapabilities{servers: legacyCapServers()}
	m.Screen = ScreenMCPServers
	m.Previous = ScreenConfigurations

	up, _ := m.Update(mcpServersMsg{servers: legacyCapServers()})
	m = up.(Model)
	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}}) // docs-server out
	got := m.SelectedMCPServers()
	if len(got) != 0 {
		t.Fatalf("the servers the person chose are %v, want none", got)
	}

	// The catalog answers again.
	up, _ = m.Update(mcpServersMsg{servers: legacyCapServers()})
	m = up.(Model)
	got = m.SelectedMCPServers()
	if len(m.MCPServers.Servers) != 1 || m.MCPServers.Servers[0].ID != "docs-server" || len(got) != 0 {
		t.Errorf("legacy servers or a deselected builtin returned: servers=%v selected=%v", m.MCPServers.Servers, got)
	}
}

// TestSpaceDeselectsTheServerUnderTheCursor pins the keys of the checklist:
// the cursor walks the list and the space bar chooses.
func TestSpaceDeselectsTheServerUnderTheCursor(t *testing.T) {
	m := capMCPScreen(t, &stubCapabilities{servers: legacyCapServers()})
	if len(m.MCPServers.Checklist.IDs) != 1 || m.MCPServers.Checklist.IDs[0] != "docs-server" {
		t.Fatalf("the checklist exposes legacy servers: %v", m.MCPServers.Checklist.IDs)
	}
	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	if m.MCPServers.Checklist.Selected["docs-server"] {
		t.Fatalf("the server under the cursor was not deselected: %v", m.MCPServers.Checklist.Selected)
	}
	if !strings.Contains(m.View(), "[ ] docs-server") {
		t.Errorf("the screen does not show the server that was left alone:\n%s", m.View())
	}

	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	if !m.MCPServers.Checklist.Selected["docs-server"] {
		t.Fatalf("the configured server was not selected again: %v", m.MCPServers.Checklist.Selected)
	}
}

// TestTheChoiceOfTheMCPServersTravelsWithTheModel pins where the choice
// lands: in the model, ready for the installer that writes the home of the
// agents.
func TestTheChoiceOfTheMCPServersTravelsWithTheModel(t *testing.T) {
	m := capMCPScreen(t, &stubCapabilities{servers: legacyCapServers()})
	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}}) // docs-server out
	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}}) // docs-server in

	got := m.SelectedMCPServers()
	if len(got) != 1 || got[0] != "docs-server" {
		t.Errorf("the servers the person chose are %v, want [docs-server]", got)
	}
}

// TestTheSkillsScreenOffersTheSkillsAndWhatTheyAreFor pins what the screen
// tells the person about the skills.
func TestTheSkillsScreenOffersTheSkillsAndWhatTheyAreFor(t *testing.T) {
	m := capSkillsScreen(t, &stubCapabilities{skills: capSkills()})
	view := m.View()
	for _, want := range []string{
		"impeccable", "better-ui",
		"The whole frontend design workflow.", "The fine polish.",
		"impeccable  recomendado", "better-ui  recomendado",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the screen does not show %q:\n%s", want, view)
		}
	}
}

// TestTheRecommendedSkillsStartChosen pins the default of the checklist of
// the skills.
func TestTheRecommendedSkillsStartChosen(t *testing.T) {
	m := capSkillsScreen(t, &stubCapabilities{skills: capSkills()})
	if !m.Skills.Checklist.Selected["impeccable"] {
		t.Errorf("the recommended skill was not chosen: %v", m.Skills.Checklist.Selected)
	}
	if !m.Skills.Checklist.Selected["better-ui"] {
		t.Errorf("the recommended skill was not chosen: %v", m.Skills.Checklist.Selected)
	}
	view := m.View()
	if !strings.Contains(view, "[x] impeccable") {
		t.Errorf("the screen does not show the chosen skill:\n%s", view)
	}
}

// TestTheChoiceOfTheSkillsTravelsWithTheModel pins where the choice of the
// skills lands: in the model.
//
// rtk is transversal and recommended, so it starts chosen like the rest: the
// person leaves alone what she does not want.
func TestTheChoiceOfTheSkillsTravelsWithTheModel(t *testing.T) {
	m := capSkillsScreen(t, &stubCapabilities{skills: capSkills()})
	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}}) // impeccable out

	got := m.SelectedSkills()
	if len(got) != 2 || got[0] != "better-ui" || got[1] != "rtk" {
		t.Errorf("the skills the person chose are %v, want [better-ui rtk]", got)
	}
}

// TestTheMCPServersAndTheSkillsAreStepsOfTheInstallation pins the place of
// the two screens in the flow: after the configurations and before the
// decision about the delegation.
func TestTheMCPServersAndTheSkillsAreStepsOfTheInstallation(t *testing.T) {
	m := New(&stubDetector{})
	m.Config = &stubConfig{}
	m.Catalog = &stubCatalog{}
	m.Auth = &stubAuth{}
	m.Capabilities = &stubCapabilities{servers: capServers(), skills: capSkills()}

	// menu -> the agents
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)

	// the agents -> the configurations
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)
	if m.Screen != ScreenConfigurations {
		t.Fatalf("the flow is at %q, want the configurations", m.Screen)
	}

	// the configurations -> the servers
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenMCPServers {
		t.Fatalf("the flow is at %q, want the MCP servers", m.Screen)
	}
	up, _ = m.Update(cmd())
	m = up.(Model)

	// the servers -> the skills
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenSkills {
		t.Fatalf("the flow is at %q, want the skills", m.Screen)
	}
	up, _ = m.Update(cmd())
	m = up.(Model)

	// the skills -> applying
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenApplying {
		t.Fatalf("the flow is at %q, want applying", m.Screen)
	}
}

// TestTheScreensOfTheCapabilitiesDoNotWriteAnything pins the scope of the
// two screens: they offer the capabilities and they carry the choice, and
// they write nothing. The installer writes the home of the agents.
func TestTheScreensOfTheCapabilitiesDoNotWriteAnything(t *testing.T) {
	config := &stubConfig{}
	catalog := &stubCatalog{}
	auth := &stubAuth{}
	m := New(&stubDetector{})
	m.Config = config
	m.Catalog = catalog
	m.Auth = auth
	m.Capabilities = &stubCapabilities{servers: capServers(), skills: capSkills()}

	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // menu -> the agents
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // the agents -> the configurations
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // the configurations -> the servers
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // the servers -> the skills
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)
	if m.Screen != ScreenSkills {
		t.Fatalf("the flow is at %q, want the skills", m.Screen)
	}

	if config.written {
		t.Error("the screens wrote the configuration of the machine")
	}
	if len(catalog.updated) != 0 {
		t.Errorf("the screens wrote %d roles, want none", len(catalog.updated))
	}
	if auth.decided {
		t.Error("the screens decided the delegation")
	}
	if len(m.SelectedMCPServers()) == 0 {
		t.Error("the choice of the servers did not travel with the model")
	}
	if len(m.SelectedSkills()) == 0 {
		t.Error("the choice of the skills did not travel with the model")
	}
}

// TestTheScreenOfTheCapabilitiesReportsTheFailureOfTheCatalog pins the
// failure: it is shown, and it is not read as a machine without capabilities.
func TestTheScreenOfTheCapabilitiesReportsTheFailureOfTheCatalog(t *testing.T) {
	caps := &stubCapabilities{err: context.DeadlineExceeded}
	m := New(nil)
	m.Capabilities = caps
	m.Screen = ScreenMCPServers
	up, _ := m.Update(m.mcpServersCmd()())
	m = up.(Model)

	if m.MCPServers.Err == nil {
		t.Fatal("the failure of the catalog was not reported")
	}
	if !strings.Contains(m.View(), "deadline exceeded") {
		t.Errorf("the screen does not show the failure:\n%s", m.View())
	}
}

// TestTheSkillsScreenGroupsThemByTheRoleThatBringsThem pins that the screen
// offers the skills grouped by the role that brings them: a person chooses
// the work, not a flat list of names.
//
// The skills that no role brings are transversal, and they are offered on
// their own.
func TestTheSkillsScreenGroupsThemByTheRoleThatBringsThem(t *testing.T) {
	m := New(nil)
	m.Capabilities = &stubCapabilities{skills: capSkills()}
	m.Catalog = &stubLevels{roles: capRoles()}
	m.Screen = ScreenSkills
	m.Previous = ScreenMCPServers
	up, _ := m.Update(m.skillsCmd()())
	m = up.(Model)

	groups := m.Skills.Groups
	if len(groups) != 3 {
		t.Fatalf("the screen holds %d groups, want 3: %+v", len(groups), groups)
	}
	if groups[0].Role != "implementer" || groups[1].Role != "reviewer" {
		t.Errorf("the groups are %q and %q, want the roles in the order they come", groups[0].Role, groups[1].Role)
	}
	if groups[2].Role != "" {
		t.Errorf("the last group is the role %q, want the transversal one", groups[2].Role)
	}
	if len(groups[2].Skills) != 1 || groups[2].Skills[0].ID != "rtk" {
		t.Errorf("the transversal group holds %+v, want rtk", groups[2].Skills)
	}

	// The checklist walks the groups in the order they are shown, so the
	// cursor is always over what the screen has under it.
	want := []string{"impeccable", "better-ui", "rtk"}
	if len(m.Skills.Checklist.IDs) != len(want) {
		t.Fatalf("the checklist holds %v, want %v", m.Skills.Checklist.IDs, want)
	}
	for i, id := range want {
		if m.Skills.Checklist.IDs[i] != id {
			t.Fatalf("the checklist is %v, want %v", m.Skills.Checklist.IDs, want)
		}
	}

	view := m.View()
	for _, header := range []string{"implementer", "reviewer", "transversales"} {
		if !strings.Contains(view, header) {
			t.Errorf("the screen does not show the group %q:\n%s", header, view)
		}
	}
}

// TestTheSkillsScreenKeepsTheChoiceWhenTheGroupsAreBuilt pins that grouping
// the skills does not take the choice of the person away.
func TestTheSkillsScreenKeepsTheChoiceWhenTheGroupsAreBuilt(t *testing.T) {
	m := New(nil)
	m.Capabilities = &stubCapabilities{skills: capSkills()}
	m.Catalog = &stubLevels{roles: capRoles()}
	m.Screen = ScreenSkills
	m.Previous = ScreenMCPServers
	up, _ := m.Update(m.skillsCmd()())
	m = up.(Model)

	// The person leaves the first skill alone.
	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	if m.Skills.Checklist.Selected["impeccable"] {
		t.Fatalf("the skill under the cursor was not deselected: %v", m.Skills.Checklist.Selected)
	}

	// The catalog answers again: the choice survives.
	up, _ = m.Update(m.skillsCmd()())
	m = up.(Model)
	if m.Skills.Checklist.Selected["impeccable"] {
		t.Errorf("the choice did not survive the list arriving again: %v", m.Skills.Checklist.Selected)
	}
}

// TestSkillsScreenScrollsLongSkillListsWithoutOverflowing pins the window of
// the list: a long catalog shows a slice around the cursor, not all of it.
func TestSkillsScreenScrollsLongSkillListsWithoutOverflowing(t *testing.T) {
	var skills []governance.Skill
	for i := 0; i < 9; i++ {
		skills = append(skills, governance.Skill{ID: fmt.Sprintf("skill-%02d", i), Version: "1.0.0"})
	}
	m := capSkillsScreen(t, &stubCapabilities{skills: skills})
	view := m.View()
	for _, want := range []string{"skill-00", "↓", "1/9 skills"} {
		if !strings.Contains(view, want) {
			t.Errorf("the screen does not show %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "skill-08") {
		t.Errorf("the screen shows the whole list instead of a window:\n%s", view)
	}
	for i := 0; i < 8; i++ {
		m, _ = key(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	view = m.View()
	for _, want := range []string{"skill-08", "↑", "9/9 skills"} {
		if !strings.Contains(view, want) {
			t.Errorf("after scrolling the screen does not show %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "skill-00") {
		t.Errorf("after scrolling the first skill is still shown:\n%s", view)
	}
}

func TestMCPHealthTracksServerAndIgnoresStaleResults(t *testing.T) {
	m := New(nil)
	m.Screen = ScreenMCPServers
	next, _ := m.Update(mcpServersMsg{servers: capServers()})
	m = next.(Model)
	probe := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("t")}
	next, cmd := m.Update(probe)
	m = next.(Model)
	first := m.MCPServers.probe
	if cmd == nil || first == nil {
		t.Fatal("probe did not start asynchronously")
	}
	m = capKey(m, tea.KeyMsg{Type: tea.KeyDown})
	next, cmd = m.Update(probe)
	m = next.(Model)
	second := m.MCPServers.probe
	if cmd == nil || second == nil || second == first {
		t.Fatal("the probe did not replace its previous request")
	}

	next, _ = m.Update(mcpProbeMsg{first, provisioner.HealthReport{Status: provisioner.HealthHealthy}})
	m = next.(Model)
	if m.MCPServers.probe != second || len(m.MCPServers.health) != 0 {
		t.Fatal("a stale result replaced the current probe")
	}
	next, _ = m.Update(mcpProbeMsg{second, provisioner.HealthReport{
		Status: provisioner.HealthUnhealthy, Error: "initialize: EOF", Stderr: "missing configuration",
	}})
	m = next.(Model)
	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")})
	if view := m.viewMCPServers(); !strings.Contains(view, "initialize: EOF") || !strings.Contains(view, "missing configuration") {
		t.Fatalf("missing failure details: %s", view)
	}
	m = capKey(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.Screen != ScreenMCPServers || m.MCPServers.showProbeDetails {
		t.Fatal("escape should close the detail without leaving the screen")
	}
}
