package tui

import (
	"context"
	"fmt"
	"maps"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// NativeProviderRoleModelsConfigurator reads and writes per-(provider, role)
// native subagent model overrides.
type NativeProviderRoleModelsConfigurator interface {
	NativeProviderRoleModels(ctx context.Context) (map[string]map[string]string, error)
	SetNativeProviderRoleModel(ctx context.Context, provider, role, model string) error
}

// NativeRoleModelsConfigurator reads and writes canonical model tiers per role
// for native host subagents.
type NativeRoleModelsConfigurator interface {
	NativeRoleModels(ctx context.Context) (map[string]string, error)
	SetNativeRoleModels(ctx context.Context, models map[string]string) error
}

type nativeRoleModelsStep int

const (
	nativeModelsStepProviders nativeRoleModelsStep = iota
	nativeModelsStepRoles
	nativeModelsStepModels
)

type nativeProviderOption struct {
	ID        string
	Name      string
	Installed bool
}

type nativeModelOption struct {
	ID   string
	Note string
}

// NativeRoleModelsScreen implements the 3-step TUI flow for configuring
// per-(provider, role) native subagent models:
// Step 1: Providers -> Step 2: Subagent Roles -> Step 3: Provider Models.
type NativeRoleModelsScreen struct {
	step             nativeRoleModelsStep
	loading          bool
	saving           bool
	providers        []nativeProviderOption
	providerPicker   Picker
	selectedProvider string
	rolePicker       Picker
	selectedRole     string
	modelOptions     []nativeModelOption
	modelPicker      Picker
	perProvider      map[string]map[string]string
	globalTiers      map[string]string
	catalog          []governance.ModelCatalogEntry
	statusMsg        string
	err              error
}

func newNativeRoleModelsScreen() NativeRoleModelsScreen {
	return NativeRoleModelsScreen{
		step:    nativeModelsStepProviders,
		loading: true,
	}
}

type nativeRoleModelsLoadedMsg struct {
	providers   []nativeProviderOption
	perProvider map[string]map[string]string
	globalTiers map[string]string
	catalog     []governance.ModelCatalogEntry
	err         error
}

type nativeRoleModelSavedMsg struct {
	provider    string
	role        string
	model       string
	perProvider map[string]map[string]string
	err         error
}

func (m Model) loadNativeRoleModelsCmd() tea.Cmd {
	providerCfg := m.NativeProviderRoleModelsConfig
	roleCfg := m.NativeAgentsConfig
	cfg := m.Config
	detect := m.Detect

	return func() tea.Msg {
		ctx := context.Background()

		var perProvider map[string]map[string]string
		if providerCfg != nil {
			loaded, err := providerCfg.NativeProviderRoleModels(ctx)
			if err != nil {
				return nativeRoleModelsLoadedMsg{err: err}
			}
			perProvider = clonePerProviderModels(loaded)
		}

		globalTiers := governance.DefaultNativeRoleModels()
		if rc, ok := providerCfg.(NativeRoleModelsConfigurator); ok {
			if loaded, err := rc.NativeRoleModels(ctx); err == nil && len(loaded) > 0 {
				globalTiers = (&governance.Config{NativeRoleModels: loaded}).EffectiveNativeRoleModels()
			}
		} else if rc, ok := roleCfg.(NativeRoleModelsConfigurator); ok {
			if loaded, err := rc.NativeRoleModels(ctx); err == nil && len(loaded) > 0 {
				globalTiers = (&governance.Config{NativeRoleModels: loaded}).EffectiveNativeRoleModels()
			}
		}

		catalog := governance.DefaultModelCatalog()
		if cfg != nil {
			if combined, err := cfg.GetCombinedCatalog(ctx); err == nil && len(combined) > 0 {
				catalog = combined
			}
		}

		installed := map[string]bool{}
		if detect != nil {
			if results, err := detect.Detect(ctx, nil); err == nil {
				for _, d := range results {
					if d.Status == agents.AgentStatusInstalled {
						installed[string(d.ID)] = true
					}
				}
			}
		}

		providers := buildNativeProviderOptions(installed, catalog)
		return nativeRoleModelsLoadedMsg{
			providers:   providers,
			perProvider: perProvider,
			globalTiers: globalTiers,
			catalog:     catalog,
		}
	}
}

func (m Model) saveNativeProviderRoleModelCmd(provider, role, model string) tea.Cmd {
	providerCfg := m.NativeProviderRoleModelsConfig
	return func() tea.Msg {
		if providerCfg == nil {
			return nativeRoleModelSavedMsg{err: fmt.Errorf("la configuración de modelos nativos no está disponible")}
		}
		ctx := context.Background()
		if err := providerCfg.SetNativeProviderRoleModel(ctx, provider, role, model); err != nil {
			return nativeRoleModelSavedMsg{err: fmt.Errorf("guardar modelo nativo: %w", err)}
		}
		updated, err := providerCfg.NativeProviderRoleModels(ctx)
		if err != nil {
			return nativeRoleModelSavedMsg{err: err}
		}
		return nativeRoleModelSavedMsg{
			provider:    provider,
			role:        role,
			model:       model,
			perProvider: clonePerProviderModels(updated),
		}
	}
}

func clonePerProviderModels(src map[string]map[string]string) map[string]map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]map[string]string, len(src))
	for p, roles := range src {
		out[p] = maps.Clone(roles)
	}
	return out
}

func buildNativeProviderOptions(installed map[string]bool, catalog []governance.ModelCatalogEntry) []nativeProviderOption {
	seen := map[string]bool{}
	var orderedIDs []string

	// Known host agent CLIs in registry order.
	for _, d := range agents.Registry() {
		id := string(d.ID)
		if !seen[id] {
			seen[id] = true
			orderedIDs = append(orderedIDs, id)
		}
	}
	// Include any additional agent IDs present in the model catalog.
	for _, offer := range governance.GroupByAgent(catalog) {
		if offer.Agent != "" && !seen[offer.Agent] {
			seen[offer.Agent] = true
			orderedIDs = append(orderedIDs, offer.Agent)
		}
	}

	var instOpts, restOpts []nativeProviderOption
	for _, id := range orderedIDs {
		opt := nativeProviderOption{
			ID:        id,
			Name:      governance.AgentName(id),
			Installed: installed[id],
		}
		if opt.Installed {
			instOpts = append(instOpts, opt)
		} else {
			restOpts = append(restOpts, opt)
		}
	}
	return append(instOpts, restOpts...)
}

func providerNativeModelOptions(provider string, catalog []governance.ModelCatalogEntry, current string) []nativeModelOption {
	var opts []nativeModelOption
	seen := map[string]bool{}
	add := func(id, note string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		opts = append(opts, nativeModelOption{ID: id, Note: note})
	}

	p := strings.ToLower(strings.TrimSpace(provider))
	switch p {
	case "antigravity":
		add("flash_lite", "nativo · tier lite")
		add("flash", "nativo · tier fast")
		add("pro", "nativo · tier reasoning")
		add(governance.NativeTierInherit, "heredar del orquestador")
	case "claude", "claude-code":
		add("haiku", "nativo · tier lite")
		add("sonnet", "nativo · tier fast")
		add("opus", "nativo · tier reasoning")
		add(governance.NativeTierInherit, "heredar del orquestador")
	}

	for _, entry := range catalog {
		agent := strings.ToLower(strings.TrimSpace(entry.Agent))
		if agent == "" {
			agent = strings.ToLower(strings.TrimSpace(entry.Provider))
		}
		if agent == p || (p == "claude-code" && agent == "claude") {
			note := entry.DisplayName
			if note == "" {
				note = "catálogo"
			}
			add(entry.ID, note)
		}
	}

	if p != "antigravity" && p != "claude" && p != "claude-code" {
		add(governance.NativeTierInherit, "heredar del orquestador")
	}

	if cur := strings.TrimSpace(current); cur != "" && !seen[cur] {
		add(cur, "configurado")
	}
	return opts
}

func (s *NativeRoleModelsScreen) syncProviderPicker() {
	opts := make([]string, 0, len(s.providers))
	for _, p := range s.providers {
		tag := ""
		if p.Installed {
			tag = " [instalado]"
		}
		customCount := len(s.perProvider[p.ID])
		summary := "por defecto"
		if customCount > 0 {
			summary = fmt.Sprintf("%d/%d pers.", customCount, len(governance.NativeSubagentRoles))
		}
		opts = append(opts, fmt.Sprintf("%-16s (%s)%s · %s", p.Name, p.ID, tag, summary))
	}
	cursor := min(s.providerPicker.Cursor, max(len(opts)-1, 0))
	s.providerPicker = Picker{Options: opts, Cursor: cursor}
}

func (s *NativeRoleModelsScreen) syncRolePicker() {
	opts := make([]string, 0, len(governance.NativeSubagentRoles))
	for _, role := range governance.NativeSubagentRoles {
		explicit := ""
		if roles, ok := s.perProvider[s.selectedProvider]; ok {
			explicit = strings.TrimSpace(roles[role])
		}
		resolved := governance.ResolveProviderNativeModel(s.selectedProvider, role, s.perProvider, s.globalTiers)
		var detail string
		if explicit != "" {
			if explicit != resolved {
				detail = fmt.Sprintf("%s (tier: %s, personalizado)", resolved, explicit)
			} else {
				detail = fmt.Sprintf("%s (personalizado)", resolved)
			}
		} else {
			globalTier := s.globalTiers[role]
			if globalTier != "" && globalTier != resolved {
				detail = fmt.Sprintf("%s (por defecto: %s)", resolved, globalTier)
			} else {
				detail = fmt.Sprintf("%s (por defecto)", resolved)
			}
		}
		opts = append(opts, fmt.Sprintf("%-12s → %s", role, detail))
	}
	cursor := min(s.rolePicker.Cursor, max(len(opts)-1, 0))
	s.rolePicker = Picker{Options: opts, Cursor: cursor}
}

func (s *NativeRoleModelsScreen) syncModelPicker() {
	explicit := ""
	if roles, ok := s.perProvider[s.selectedProvider]; ok {
		explicit = strings.TrimSpace(roles[s.selectedRole])
	}
	resolved := governance.ResolveProviderNativeModel(s.selectedProvider, s.selectedRole, s.perProvider, s.globalTiers)
	active := explicit
	if active == "" {
		active = resolved
	} else if resolved != "" && resolved != explicit {
		active = resolved
	}

	s.modelOptions = providerNativeModelOptions(s.selectedProvider, s.catalog, explicit)
	opts := make([]string, 0, len(s.modelOptions))
	activeIdx := 0
	for i, mo := range s.modelOptions {
		mark := "[ ]"
		if mo.ID == active || (explicit != "" && mo.ID == explicit) {
			mark = "[x]"
			activeIdx = i
		}
		if mo.Note != "" {
			opts = append(opts, fmt.Sprintf("%s %-26s · %s", mark, mo.ID, mo.Note))
		} else {
			opts = append(opts, fmt.Sprintf("%s %s", mark, mo.ID))
		}
	}
	s.modelPicker = Picker{Options: opts, Cursor: activeIdx}
}

func (m Model) updateNativeRoleModels(msg tea.Msg) (tea.Model, tea.Cmd) {
	s := &m.NativeRoleModels
	switch msg := msg.(type) {
	case nativeRoleModelsLoadedMsg:
		s.loading = false
		s.err = msg.err
		if msg.err != nil {
			return m, nil
		}
		s.providers = msg.providers
		s.perProvider = msg.perProvider
		s.globalTiers = msg.globalTiers
		s.catalog = msg.catalog
		s.syncProviderPicker()
		return m, nil

	case nativeRoleModelSavedMsg:
		s.saving = false
		s.err = msg.err
		if msg.err != nil {
			return m, nil
		}
		s.perProvider = msg.perProvider
		s.step = nativeModelsStepRoles
		s.syncProviderPicker()
		s.syncRolePicker()
		s.statusMsg = fmt.Sprintf("Guardado: %s / %s → %s", msg.provider, msg.role, msg.model)
		return m, nil

	case tea.KeyMsg:
		if s.loading || s.saving {
			if msg.String() == "esc" {
				m.popScreen()
			}
			return m, nil
		}
		if s.err != nil {
			if msg.String() == "esc" {
				s.err = nil
				m.popScreen()
			}
			return m, nil
		}

		switch s.step {
		case nativeModelsStepProviders:
			switch msg.String() {
			case "esc":
				m.popScreen()
				return m, nil
			case "up", "k":
				s.providerPicker.Move(-1)
			case "down", "j":
				s.providerPicker.Move(1)
			case "enter":
				if len(s.providers) == 0 || s.providerPicker.Cursor >= len(s.providers) {
					return m, nil
				}
				s.selectedProvider = s.providers[s.providerPicker.Cursor].ID
				s.selectedRole = ""
				s.statusMsg = ""
				s.step = nativeModelsStepRoles
				s.rolePicker.Cursor = 0
				s.syncRolePicker()
			}

		case nativeModelsStepRoles:
			switch msg.String() {
			case "esc":
				s.statusMsg = ""
				s.step = nativeModelsStepProviders
				return m, nil
			case "up", "k":
				s.statusMsg = ""
				s.rolePicker.Move(-1)
			case "down", "j":
				s.statusMsg = ""
				s.rolePicker.Move(1)
			case "enter":
				if s.rolePicker.Cursor >= len(governance.NativeSubagentRoles) {
					return m, nil
				}
				s.statusMsg = ""
				s.selectedRole = governance.NativeSubagentRoles[s.rolePicker.Cursor]
				s.step = nativeModelsStepModels
				s.syncModelPicker()
			}

		case nativeModelsStepModels:
			switch msg.String() {
			case "esc":
				s.step = nativeModelsStepRoles
				return m, nil
			case "up", "k":
				s.modelPicker.Move(-1)
			case "down", "j":
				s.modelPicker.Move(1)
			case "enter":
				if len(s.modelOptions) == 0 || s.modelPicker.Cursor >= len(s.modelOptions) {
					return m, nil
				}
				chosen := s.modelOptions[s.modelPicker.Cursor].ID
				s.saving = true
				return m, m.saveNativeProviderRoleModelCmd(s.selectedProvider, s.selectedRole, chosen)
			}
		}
	}
	return m, nil
}

func (m Model) viewNativeRoleModels() string {
	s := m.NativeRoleModels
	pw := panelWidth(m.Width)
	titleText := "pandorx — modelos de subagentes nativos"

	if s.loading {
		footer := renderFooter([]keyBind{{Key: "Esc", Label: "volver"}}, m.Width)
		return renderShell(titleText, m.breadcrumbs(), renderCallout("loading", "Cargando proveedores y catálogo de modelos…", m.Width), footer, m.Width)
	}
	if s.err != nil {
		footer := renderFooter([]keyBind{{Key: "Esc", Label: "volver"}}, m.Width)
		return renderShell(titleText, m.breadcrumbs(), renderCallout("error", s.err.Error(), m.Width), footer, m.Width)
	}

	switch s.step {
	case nativeModelsStepRoles:
		providerLabel := fmt.Sprintf("%s (%s)", governance.AgentName(s.selectedProvider), s.selectedProvider)
		maxVis := listMaxVisible(m.Height, 11)
		listView := renderScrollableList(s.rolePicker, maxVis, m.Width)
		parts := []string{
			subtitle("Paso 2/3 · Roles de subagentes para " + bold(providerLabel)),
			hintStyle.Width(effectiveWidth(m.Width) - 2).Render("Selecciona un rol para asignar su modelo nativo en este proveedor."),
			"",
			panelStyle.Width(pw).Render(listView),
		}
		if s.statusMsg != "" {
			parts = append(parts, "", success("✓ "+s.statusMsg))
		}
		footer := renderFooter([]keyBind{
			{Key: "↑/↓", Label: "rol"},
			{Key: "Enter", Label: "elegir modelo"},
			{Key: "Esc", Label: "proveedores"},
		}, m.Width)
		return renderShell(titleText, m.breadcrumbs(s.selectedProvider), join(parts...), footer, m.Width)

	case nativeModelsStepModels:
		providerLabel := fmt.Sprintf("%s (%s)", governance.AgentName(s.selectedProvider), s.selectedProvider)
		maxVis := listMaxVisible(m.Height, 11)
		var body string
		if s.saving {
			body = renderCallout("loading", "Guardando modelo para "+s.selectedProvider+" / "+s.selectedRole+"…", m.Width)
		} else {
			listView := renderScrollableList(s.modelPicker, maxVis, m.Width)
			body = join(
				subtitle(fmt.Sprintf("Paso 3/3 · Modelo para %s / %s", bold(providerLabel), bold(s.selectedRole))),
				hintStyle.Width(effectiveWidth(m.Width)-2).Render("Elige un modelo o alias nativo para este rol en "+s.selectedProvider+"."),
				"",
				panelStyle.Width(pw).Render(listView),
			)
		}
		footer := renderFooter([]keyBind{
			{Key: "↑/↓", Label: "modelo"},
			{Key: "Enter", Label: "guardar"},
			{Key: "Esc", Label: "roles"},
		}, m.Width)
		return renderShell(titleText, m.breadcrumbs(s.selectedProvider, s.selectedRole), body, footer, m.Width)

	default:
		if len(s.providers) == 0 {
			footer := renderFooter([]keyBind{{Key: "Esc", Label: "volver"}}, m.Width)
			return renderShell(titleText, m.breadcrumbs(), renderCallout("empty", "No hay proveedores disponibles en el catálogo.", m.Width), footer, m.Width)
		}
		maxVis := listMaxVisible(m.Height, 11)
		listView := renderScrollableList(s.providerPicker, maxVis, m.Width)
		body := join(
			subtitle("Paso 1/3 · Proveedor anfitrión"),
			hintStyle.Width(effectiveWidth(m.Width)-2).Render("Elige el proveedor cuyos subagentes nativos quieres configurar."),
			"",
			panelStyle.Width(pw).Render(listView),
		)
		footer := renderFooter([]keyBind{
			{Key: "↑/↓", Label: "proveedor"},
			{Key: "Enter", Label: "ver roles"},
			{Key: "Esc", Label: "menú"},
		}, m.Width)
		return renderShell(titleText, m.breadcrumbs(), body, footer, m.Width)
	}
}
