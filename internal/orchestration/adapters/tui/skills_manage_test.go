package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
)

// loaderManifest is a Manifest that also reads its targets back.
type loaderManifest struct {
	targets agents.ManifestTargets
	saved   []agents.ManifestTargets
}

func (l *loaderManifest) LoadTargets(context.Context) (agents.ManifestTargets, error) {
	return l.targets, nil
}

func (l *loaderManifest) SaveTargets(_ context.Context, t agents.ManifestTargets) error {
	l.saved = append(l.saved, t)
	return nil
}

type stubSkillsCaps struct{ skills []governance.Skill }

func (c *stubSkillsCaps) ListMCPServers(context.Context) ([]governance.MCPServer, error) {
	return nil, nil
}
func (c *stubSkillsCaps) SeedMCPServers(context.Context) error { return nil }
func (c *stubSkillsCaps) ListSkills(context.Context) ([]governance.Skill, error) {
	return c.skills, nil
}
func (c *stubSkillsCaps) SeedSkills(context.Context) error { return nil }

// recordingHarvester answers the scan with two skills and records requests.
type recordingHarvester struct {
	requests []apply_skills.HarvestRequest
	err      error
	skipped  []apply_skills.Skipped
}

func (h *recordingHarvester) Harvest(_ context.Context, req apply_skills.HarvestRequest) (*apply_skills.HarvestReport, error) {
	h.requests = append(h.requests, req)
	if h.err != nil {
		return nil, h.err
	}
	found := []apply_skills.HarvestedSkill{
		{ID: "new-one", FromAgent: agents.AgentCodex, SourcePath: "/h/.codex/skills/new-one", Action: "would_centralize"},
		{ID: "old-one", FromAgent: agents.AgentClaude, SourcePath: "/h/.claude/skills/old-one", Action: "would_centralize", Existed: true},
	}
	report := &apply_skills.HarvestReport{DryRun: req.DryRun}
	if req.DryRun {
		report.Centralized = found
		return report, nil
	}
	for _, f := range found {
		for _, id := range req.Only {
			if id == f.ID {
				f.Action = "centralized"
				report.Centralized = append(report.Centralized, f)
			}
		}
	}
	report.Skipped = h.skipped
	return report, nil
}

type countingSyncer struct{ calls int }

func (s *countingSyncer) Sync(context.Context) (*apply_skills.SyncReport, error) {
	s.calls++
	return &apply_skills.SyncReport{}, nil
}

func testSkillsModel(manifest *loaderManifest, harvester Harvester, caps *stubSkillsCaps) Model {
	m := New(&stubDetector{results: []agents.Detection{
		{ID: agents.AgentClaude, Status: agents.AgentStatusInstalled},
		{ID: agents.AgentCodex, Status: agents.AgentStatusInstalled},
		{ID: agents.AgentOpenCode, Status: agents.AgentStatusNotInstalled},
	}})
	m.Capabilities = caps
	m.Manifest = manifest
	m.Harvester = harvester
	m.Syncer = &countingSyncer{}
	return m
}

func twoSkills() *stubSkillsCaps {
	return &stubSkillsCaps{skills: []governance.Skill{{ID: "go-testing"}, {ID: "a-very-long-skill-name"}}}
}

func key(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	updated, cmd := m.Update(k)
	return updated.(Model), cmd
}

func typed(m Model, r rune) (Model, tea.Cmd) {
	return key(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
}

// deliver runs a command and feeds its message back, returning the next command.
func deliver(t *testing.T, m Model, cmd tea.Cmd) (Model, tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a command")
	}
	updated, next := m.Update(cmd())
	return updated.(Model), next
}

func openSubmenu(m Model) Model {
	m.Menu.Picker.Cursor = menuSkillsManage
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	return m
}

func TestManageSkillsOpensASubmenuAndEscGoesUp(t *testing.T) {
	m := openSubmenu(testSkillsModel(&loaderManifest{}, &recordingHarvester{}, twoSkills()))
	if m.Quitting || m.Screen != ScreenSkillsManage || m.Previous != ScreenMenu {
		t.Fatalf("screen=%q previous=%q quitting=%v", m.Screen, m.Previous, m.Quitting)
	}
	view := m.View()
	if !strings.Contains(view, skillsManageDetect) || !strings.Contains(view, skillsManageAgents) {
		t.Fatalf("submenu entries missing:\n%s", view)
	}
	if strings.Contains(view, "MCP") || len(m.SkillsManage.Picker.Options) != 3 {
		t.Fatalf("the skills menu still exposes MCP management:\n%s", view)
	}
	if !strings.Contains(view, "╭") || !strings.Contains(view, "╰") {
		t.Fatalf("the submenu panel is not rounded:\n%s", view)
	}

	d, cmd := key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if d.Screen != ScreenSkillsDetect || cmd == nil {
		t.Fatalf("first entry opened %q", d.Screen)
	}
	d, _ = key(d, tea.KeyMsg{Type: tea.KeyEsc})
	if d.Screen != ScreenSkillsManage {
		t.Fatalf("esc went to %q, want the submenu", d.Screen)
	}

	a, _ := key(m, tea.KeyMsg{Type: tea.KeyDown})
	a, cmd = key(a, tea.KeyMsg{Type: tea.KeyEnter})
	if a.Screen != ScreenSkillsAgents || cmd == nil {
		t.Fatalf("second entry opened %q", a.Screen)
	}
	a, _ = key(a, tea.KeyMsg{Type: tea.KeyEsc})
	if a.Screen != ScreenSkillsManage {
		t.Fatalf("esc went to %q, want the submenu", a.Screen)
	}
	a, _ = key(a, tea.KeyMsg{Type: tea.KeyEsc})
	if a.Screen != ScreenMenu || a.Quitting {
		t.Fatalf("esc went to %q (quitting=%v), want the menu", a.Screen, a.Quitting)
	}
}

func TestSkillsManagementInstallShortcutOpensSkillsWithoutApply(t *testing.T) {
	m := openSubmenu(testSkillsModel(&loaderManifest{}, &recordingHarvester{}, twoSkills()))
	m.SkillsManage.Picker.Cursor = skillsEntryInstall
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.Screen != ScreenSkills || !m.Skills.manageOnly || cmd == nil {
		t.Fatal("the install shortcut did not open skills directly")
	}
	next, _ = m.Update(cmd())
	m = next.(Model)
	if m.Screen != ScreenSkills || len(m.Skills.Skills) == 0 {
		t.Fatal("the shortcut did not load skills")
	}
	if !m.Skills.manageOnly {
		t.Fatal("the shortcut should not start setup/apply")
	}
}

// scanned opens Screen A and delivers the dry-run result.
func scanned(t *testing.T, h *recordingHarvester) Model {
	t.Helper()
	m := openSubmenu(testSkillsModel(&loaderManifest{}, h, twoSkills()))
	m, cmd := key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.View(), skillsDetectScanning) {
		t.Fatal("no scanning text while running")
	}
	m, _ = deliver(t, m, cmd)
	return m
}

func TestDetectScanIsADryRunAndShowsTheReview(t *testing.T) {
	h := &recordingHarvester{}
	m := scanned(t, h)
	if len(h.requests) != 1 || !h.requests[0].DryRun || len(h.requests[0].Only) != 0 {
		t.Fatalf("requests = %+v", h.requests)
	}
	view := m.View()
	if strings.Contains(view, skillsDetectScanning) {
		t.Error("spinner text left on screen")
	}
	for _, want := range []string{"new-one", "codex", "nuevo", "old-one", "claude", skillsCentralized} {
		if !strings.Contains(view, want) {
			t.Errorf("review misses %q:\n%s", want, view)
		}
	}
	if !m.SkillsDetect.Found[0].Checked || m.SkillsDetect.Found[1].Checked {
		t.Error("new skills must start checked and centralized ones unchecked")
	}
}

func TestDetectReviewToggles(t *testing.T) {
	m := scanned(t, &recordingHarvester{})
	m, _ = typed(m, 'a')
	if !m.SkillsDetect.Found[0].Checked || !m.SkillsDetect.Found[1].Checked {
		t.Fatal("a did not check all")
	}
	m, _ = typed(m, 'a')
	if m.SkillsDetect.Found[0].Checked || m.SkillsDetect.Found[1].Checked {
		t.Fatal("a did not uncheck all")
	}
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyDown})
	m, _ = key(m, tea.KeyMsg{Type: tea.KeySpace})
	if !m.SkillsDetect.Found[1].Checked {
		t.Fatal("space did not toggle the skill under the cursor")
	}
}

func TestDetectCentralizesOnlyTheCheckedSkills(t *testing.T) {
	h := &recordingHarvester{skipped: []apply_skills.Skipped{{Skill: "bad", Reason: "no SKILL.md"}}}
	m := scanned(t, h)
	m, cmd := key(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, reload := deliver(t, m, cmd)
	if len(h.requests) != 2 || h.requests[1].DryRun || len(h.requests[1].Only) != 1 || h.requests[1].Only[0] != "new-one" {
		t.Fatalf("requests = %+v", h.requests)
	}
	view := m.View()
	if !strings.Contains(view, "new-one  centralizada") || !strings.Contains(view, "bad  omitida: no SKILL.md") {
		t.Fatalf("per-skill outcome missing:\n%s", view)
	}
	if strings.Contains(view, "old-one") {
		t.Error("an unchecked skill was reported")
	}
	if reload == nil {
		t.Fatal("the catalog is not reloaded")
	}
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.Screen != ScreenSkillsManage {
		t.Fatalf("enter on the result went to %q", m.Screen)
	}
}

func TestDetectEscCancelsWithoutWriting(t *testing.T) {
	h := &recordingHarvester{}
	m := scanned(t, h)
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.Screen != ScreenSkillsManage || len(h.requests) != 1 {
		t.Fatalf("screen=%q requests=%d", m.Screen, len(h.requests))
	}
}

func TestDetectErrorsClearTheSpinner(t *testing.T) {
	m := openSubmenu(testSkillsModel(&loaderManifest{}, &recordingHarvester{err: errors.New("boom")}, twoSkills()))
	m, cmd := key(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = deliver(t, m, cmd)
	view := m.View()
	if !strings.Contains(view, "Scan failed: boom") || strings.Contains(view, "Scanning") || m.SkillsDetect.Running {
		t.Fatalf("scan error not rendered cleanly:\n%s", view)
	}

	h := &recordingHarvester{}
	m = scanned(t, h)
	h.err = errors.New("disk full")
	m, cmd = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = deliver(t, m, cmd)
	view = m.View()
	if !strings.Contains(view, "Harvest failed: disk full") || strings.Contains(view, "Centralizing") {
		t.Fatalf("harvest error not rendered cleanly:\n%s", view)
	}
}

func TestDetectWithNothingFound(t *testing.T) {
	m := openSubmenu(testSkillsModel(&loaderManifest{}, &emptyHarvester{}, twoSkills()))
	m, cmd := key(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = deliver(t, m, cmd)
	if !strings.Contains(m.View(), skillsNoLooseSkills) {
		t.Fatalf("view:\n%s", m.View())
	}
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.Screen != ScreenSkillsManage {
		t.Fatalf("no way back: %q", m.Screen)
	}
}

type emptyHarvester struct{}

func (emptyHarvester) Harvest(context.Context, apply_skills.HarvestRequest) (*apply_skills.HarvestReport, error) {
	return &apply_skills.HarvestReport{}, nil
}

// agentsScreen opens Screen B and delivers its data.
func agentsScreen(t *testing.T, mf *loaderManifest, caps *stubSkillsCaps) Model {
	t.Helper()
	m := openSubmenu(testSkillsModel(mf, &recordingHarvester{}, caps))
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyDown})
	m, cmd := key(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = deliver(t, m, cmd)
	return m
}

func TestAgentListShowsInstalledAgentsWithCounts(t *testing.T) {
	mf := &loaderManifest{targets: agents.ManifestTargets{
		AgentSkills: map[agents.AgentID][]string{agents.AgentClaude: {"go-testing"}},
	}}
	view := agentsScreen(t, mf, twoSkills()).View()
	if !strings.Contains(view, "claude") || !strings.Contains(view, "1 skills asignadas") || !strings.Contains(view, "codex") {
		t.Fatalf("agent list:\n%s", view)
	}
	if strings.Contains(view, "opencode") {
		t.Error("an agent that is not installed is listed")
	}
}

func TestAgentSkillsRenderPreloadedAssignmentsGreen(t *testing.T) {
	mf := &loaderManifest{targets: agents.ManifestTargets{
		AgentSkills: map[agents.AgentID][]string{agents.AgentClaude: {"go-testing"}},
	}}
	m := agentsScreen(t, mf, twoSkills())
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	view := m.View()
	if !strings.Contains(view, "[x] go-testing") || !strings.Contains(view, "[ ] a-very-long-skill-name") {
		t.Fatalf("checkboxes:\n%s", view)
	}
	// Colors are off under test, so assert the style choice directly.
	if successStyle.GetForeground() == (lipgloss.NoColor{}) {
		t.Error("assigned rows have no green foreground")
	}
}

func TestAgentSkillsSaveOnlyThatAgentAndSync(t *testing.T) {
	mf := &loaderManifest{targets: agents.ManifestTargets{
		AgentSkills: map[agents.AgentID][]string{agents.AgentCodex: {"go-testing"}},
	}}
	m := agentsScreen(t, mf, twoSkills())
	syncer := m.Syncer.(*countingSyncer)
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyEnter}) // claude
	m, _ = key(m, tea.KeyMsg{Type: tea.KeySpace})
	if !strings.Contains(m.View(), skillsUnsavedMarker) {
		t.Error("no unsaved marker after a toggle")
	}
	m, cmd := typed(m, 's')
	if len(mf.saved) != 1 {
		t.Fatalf("saved %d times", len(mf.saved))
	}
	got := mf.saved[0]
	if len(got.AgentSkills[agents.AgentClaude]) != 1 || got.AgentSkills[agents.AgentClaude][0] != "go-testing" {
		t.Fatalf("claude skills = %v", got.AgentSkills)
	}
	if other := got.AgentSkills[agents.AgentCodex]; len(other) != 1 || other[0] != "go-testing" {
		t.Fatalf("another agent was touched: %v", other)
	}
	m, _ = deliver(t, m, cmd)
	if syncer.calls != 1 {
		t.Fatalf("sync ran %d times", syncer.calls)
	}
	if !strings.Contains(m.View(), fmt.Sprintf(skillsSavedStatus, 1, "claude")) || strings.Contains(m.View(), skillsUnsavedMarker) {
		t.Fatalf("status line:\n%s", m.View())
	}
}

func TestAgentSkillsEscWarnsBeforeDiscarding(t *testing.T) {
	m := agentsScreen(t, &loaderManifest{}, twoSkills())
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = key(m, tea.KeyMsg{Type: tea.KeySpace})
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.SkillsAgents.Current == "" || !m.SkillsAgents.Warned || !strings.Contains(m.View(), skillsUnsavedMarker) {
		t.Fatalf("first esc must warn:\n%s", m.View())
	}
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.SkillsAgents.Current != "" || m.Screen != ScreenSkillsAgents {
		t.Fatal("second esc must return to the agent list")
	}
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.SkillsAgents.Draft["go-testing"] {
		t.Error("discarded change came back")
	}
}

func TestLongSkillListsScrollWithConstantRowWidth(t *testing.T) {
	caps := &stubSkillsCaps{}
	for i := 0; i < 100; i++ {
		caps.skills = append(caps.skills, governance.Skill{ID: fmt.Sprintf("skill-%d-%s", i, strings.Repeat("x", i%7))})
	}
	m := agentsScreen(t, &loaderManifest{targets: agents.ManifestTargets{
		AgentSkills: map[agents.AgentID][]string{agents.AgentClaude: {"skill-3-xxx"}},
	}}, caps)
	m.Height = 20
	m, _ = key(m, tea.KeyMsg{Type: tea.KeyEnter})

	rowWidthOf := func(m Model) (int, int) {
		width, rows := -1, 0
		for _, l := range strings.Split(m.View(), "\n") {
			if strings.Contains(l, "[ ] skill-") || strings.Contains(l, "[x] skill-") {
				rows++
				if width == -1 {
					width = lipgloss.Width(l)
				} else if lipgloss.Width(l) != width {
					t.Fatalf("row width %d differs from %d: %q", lipgloss.Width(l), width, l)
				}
			}
		}
		return width, rows
	}
	width, rows := rowWidthOf(m)
	if rows == 0 || rows >= 100 || rows > m.visibleRows() {
		t.Fatalf("rows drawn = %d, visible = %d", rows, m.visibleRows())
	}
	for i := 0; i < 60; i++ {
		m, _ = key(m, tea.KeyMsg{Type: tea.KeyDown})
		if w, _ := rowWidthOf(m); w != width {
			t.Fatalf("row width changed to %d while scrolling", w)
		}
	}
	view := m.View()
	if !strings.Contains(view, "61/100") {
		t.Errorf("no n/N indicator:\n%s", view)
	}
	if strings.Contains(view, "skill-0-") {
		t.Error("the window did not scroll")
	}
}

func TestSkillsManageViewRendersPanelCursorAndFooter(t *testing.T) {
	m := openSubmenu(testSkillsModel(&loaderManifest{}, &recordingHarvester{}, twoSkills()))
	view := m.View()
	if !strings.Contains(view, "╭") || !strings.Contains(view, "╰") {
		t.Fatalf("the submenu panel is not rounded:\n%s", view)
	}
	if !strings.Contains(view, "> ") {
		t.Fatalf("no cursor row:\n%s", view)
	}
	if !strings.Contains(view, "[Enter]") || !strings.Contains(view, "[Esc]") {
		t.Fatalf("the submenu footer misses the key caps:\n%s", view)
	}
}

func TestSkillsDetectViewRendersPanelCursorAndFooter(t *testing.T) {
	m := scanned(t, &recordingHarvester{})
	view := m.View()
	if !strings.Contains(view, "╭") || !strings.Contains(view, "╰") {
		t.Fatalf("the detect panel is not rounded:\n%s", view)
	}
	if !strings.Contains(view, "> ") {
		t.Fatalf("no cursor row:\n%s", view)
	}
	if !strings.Contains(view, "[Space]") || !strings.Contains(view, "[A]") || !strings.Contains(view, "[Enter]") || !strings.Contains(view, "[Esc]") {
		t.Fatalf("the detect footer misses the key caps:\n%s", view)
	}
}

func TestSkillsAgentsViewRendersPanelCursorAndFooter(t *testing.T) {
	m := agentsScreen(t, &loaderManifest{}, twoSkills())
	view := m.View()
	if !strings.Contains(view, "╭") || !strings.Contains(view, "╰") {
		t.Fatalf("the agent list panel is not rounded:\n%s", view)
	}
	if !strings.Contains(view, "> ") {
		t.Fatalf("no cursor row:\n%s", view)
	}
	if !strings.Contains(view, "[Enter]") || !strings.Contains(view, "[Esc]") {
		t.Fatalf("the agent list footer misses the key caps:\n%s", view)
	}
}

func TestAllSkillsScreensStayWithinTheTerminalWidth(t *testing.T) {
	previous := viewWidth
	viewWidth = 100
	t.Cleanup(func() { viewWidth = previous })

	check := func(name string, view string) {
		t.Helper()
		for i, line := range strings.Split(view, "\n") {
			if w := lipgloss.Width(line); w > viewWidth {
				t.Errorf("%s: line %d is %d cells wide, terminal is %d: %q", name, i, w, viewWidth, line)
			}
		}
	}

	m := openSubmenu(testSkillsModel(&loaderManifest{}, &recordingHarvester{}, twoSkills()))
	check("submenu", m.View())

	m, cmd := key(m, tea.KeyMsg{Type: tea.KeyEnter})
	check("scanning", m.View())
	m, _ = deliver(t, m, cmd)
	check("review", m.View())

	m, cmd = key(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = deliver(t, m, cmd)
	check("result", m.View())

	a := agentsScreen(t, &loaderManifest{}, twoSkills())
	check("agents", a.View())

	a, _ = key(a, tea.KeyMsg{Type: tea.KeyEnter})
	check("agent skills", a.View())
}
