package tui

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

type fakeNativeProviderRoleModels struct {
	perProvider map[string]map[string]string
	globalTiers map[string]string
	sets        [][3]string
	saveErr     error
}

func (f *fakeNativeProviderRoleModels) NativeProviderRoleModels(context.Context) (map[string]map[string]string, error) {
	if len(f.perProvider) == 0 {
		return nil, nil
	}
	out := make(map[string]map[string]string, len(f.perProvider))
	for p, roles := range f.perProvider {
		out[p] = maps.Clone(roles)
	}
	return out, nil
}

func (f *fakeNativeProviderRoleModels) SetNativeProviderRoleModel(_ context.Context, provider, role, model string) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.sets = append(f.sets, [3]string{provider, role, model})
	if f.perProvider == nil {
		f.perProvider = map[string]map[string]string{}
	}
	if f.perProvider[provider] == nil {
		f.perProvider[provider] = map[string]string{}
	}
	f.perProvider[provider][role] = model
	return nil
}

func (f *fakeNativeProviderRoleModels) NativeRoleModels(context.Context) (map[string]string, error) {
	if f.globalTiers == nil {
		return governance.DefaultNativeRoleModels(), nil
	}
	return maps.Clone(f.globalTiers), nil
}

func (f *fakeNativeProviderRoleModels) SetNativeRoleModels(_ context.Context, models map[string]string) error {
	f.globalTiers = maps.Clone(models)
	return nil
}

func openNativeRoleModelsScreen(t *testing.T, detector Detector, fake *fakeNativeProviderRoleModels) Model {
	t.Helper()
	m := New(detector)
	m.Width = 80
	m.Height = 30
	m.NativeProviderRoleModelsConfig = fake
	m.Menu.Picker.Cursor = menuNativeRoleModels
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.Screen != ScreenNativeRoleModels {
		t.Fatalf("screen = %v, want ScreenNativeRoleModels", m.Screen)
	}
	return m
}

func TestNativeRoleModelsThreeStepFlowAndEscNavigation(t *testing.T) {
	det := &pDetector{results: []agents.Detection{
		{ID: agents.AgentAntigravity, Status: agents.AgentStatusInstalled},
		{ID: agents.AgentClaude, Status: agents.AgentStatusInstalled},
	}}
	fake := &fakeNativeProviderRoleModels{}
	m := openNativeRoleModelsScreen(t, det, fake)

	// Step 1: Providers list installed & catalog providers with [instalado] badge.
	view1 := m.View()
	for _, want := range []string{"Paso 1/3", "antigravity", "claude", "codex", "[instalado]"} {
		if !strings.Contains(view1, want) {
			t.Fatalf("step 1 view missing %q:\n%s", want, view1)
		}
	}

	// Move cursor to antigravity (installed providers come first: claude at 0, antigravity at 1).
	m = press(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEnter})

	// Step 2: Roles list the 3 subagent roles for antigravity.
	if m.NativeRoleModels.step != nativeModelsStepRoles {
		t.Fatalf("step = %v, want nativeModelsStepRoles", m.NativeRoleModels.step)
	}
	if m.NativeRoleModels.selectedProvider != "antigravity" {
		t.Fatalf("selectedProvider = %q, want antigravity", m.NativeRoleModels.selectedProvider)
	}
	view2 := m.View()
	for _, want := range []string{"Paso 2/3", "antigravity", "researcher", "implementer", "reviewer", "flash_lite", "flash", "pro"} {
		if !strings.Contains(view2, want) {
			t.Fatalf("step 2 view missing %q:\n%s", want, view2)
		}
	}
	if strings.Contains(view2, "orchestrator") && strings.Contains(view2, "orchestrator  →") {
		t.Fatalf("step 2 should only list the 3 subagent roles:\n%s", view2)
	}

	// Select implementer (row 1) -> Step 3.
	m = press(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.NativeRoleModels.step != nativeModelsStepModels {
		t.Fatalf("step = %v, want nativeModelsStepModels", m.NativeRoleModels.step)
	}
	view3 := m.View()
	for _, want := range []string{"Paso 3/3", "antigravity", "implementer", "flash_lite", "flash", "pro", "inherit"} {
		if !strings.Contains(view3, want) {
			t.Fatalf("step 3 view missing %q:\n%s", want, view3)
		}
	}

	// Esc from Step 3 returns to Step 2 without persisting.
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.NativeRoleModels.step != nativeModelsStepRoles {
		t.Fatalf("after Esc from step 3, step = %v, want nativeModelsStepRoles", m.NativeRoleModels.step)
	}
	if len(fake.sets) != 0 {
		t.Fatalf("expected no persisted sets after Esc, got %v", fake.sets)
	}

	// Re-enter Step 3 for implementer and choose "pro" (next down from "flash").
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = press(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEnter})

	if len(fake.sets) != 1 || fake.sets[0] != [3]string{"antigravity", "implementer", "pro"} {
		t.Fatalf("persisted sets = %v, want [antigravity implementer pro]", fake.sets)
	}
	if m.NativeRoleModels.step != nativeModelsStepRoles {
		t.Fatalf("after saving model, step = %v, want nativeModelsStepRoles", m.NativeRoleModels.step)
	}
	afterSaveView := m.View()
	if !strings.Contains(afterSaveView, "Guardado: antigravity / implementer → pro") {
		t.Fatalf("missing save confirmation in Step 2 view:\n%s", afterSaveView)
	}
	if !strings.Contains(afterSaveView, "implementer  → pro (personalizado)") {
		t.Fatalf("missing updated model in Step 2 view:\n%s", afterSaveView)
	}

	// Esc from Step 2 returns to Step 1.
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.NativeRoleModels.step != nativeModelsStepProviders {
		t.Fatalf("after Esc from step 2, step = %v, want nativeModelsStepProviders", m.NativeRoleModels.step)
	}

	// Esc from Step 1 returns to ScreenMenu.
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.Screen != ScreenMenu {
		t.Fatalf("after Esc from step 1, screen = %v, want ScreenMenu", m.Screen)
	}
}

func TestNativeRoleModelsProviderOptionsAndWidth(t *testing.T) {
	tests := []struct {
		provider string
		wants    []string
	}{
		{
			provider: "antigravity",
			wants:    []string{"flash_lite", "flash", "pro", "inherit", "gemini-3.8-flash-medium"},
		},
		{
			provider: "claude",
			wants:    []string{"haiku", "sonnet", "opus", "inherit", "claude-sonnet-4-6"},
		},
		{
			provider: "codex",
			wants:    []string{"gpt-6.1-sol", "inherit"},
		},
		{
			provider: "junie",
			wants:    []string{"junie/junie-lite", "inherit"},
		},
		{
			provider: "opencode",
			wants:    []string{"opencode/big-pickle", "inherit"},
		},
	}

	catalog := governance.DefaultModelCatalog()
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			opts := providerNativeModelOptions(tt.provider, catalog, "")
			ids := make([]string, len(opts))
			for i, o := range opts {
				ids[i] = o.ID
			}
			joined := strings.Join(ids, "\n")
			for _, want := range tt.wants {
				if !strings.Contains(joined, want) {
					t.Fatalf("%s options missing %q: %v", tt.provider, want, ids)
				}
			}
		})
	}

	// Rendered views fit 80 columns across all 3 steps.
	m := openNativeRoleModelsScreen(t, &pDetector{}, &fakeNativeProviderRoleModels{})
	for step := range 3 {
		view := m.View()
		for i, line := range strings.Split(view, "\n") {
			if w := lipgloss.Width(line); w > 80 {
				t.Errorf("step %d line %d exceeds 80 cols (%d): %q", step+1, i, w, line)
			}
		}
		if step < 2 {
			m = press(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		}
	}
}

func TestNativeRoleModelsHandlesSaveError(t *testing.T) {
	fake := &fakeNativeProviderRoleModels{saveErr: errors.New("disk full")}
	m := openNativeRoleModelsScreen(t, &pDetector{}, fake)
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEnter}) // Step 2
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEnter}) // Step 3
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEnter}) // Save -> error
	if !strings.Contains(m.View(), "disk full") {
		t.Fatalf("expected error callout in view:\n%s", m.View())
	}
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.Screen != ScreenMenu {
		t.Fatalf("esc on error should return to ScreenMenu, got %v", m.Screen)
	}
}
