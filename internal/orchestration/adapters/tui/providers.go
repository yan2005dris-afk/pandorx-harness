package tui

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/junie"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mcode"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/opencode"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// credentialProviders are the providers whose credential the machine may
// hold. Derived from the Provider registry instead of being a literal list.
var credentialProviders = func() []string {
	var out []string
	for _, desc := range governance.AllProviders() {
		if desc.HasCredentialKey {
			out = append(out, desc.ID)
		}
	}
	return out
}()

// ProviderItem represents a known LLM provider and its credential status.
type ProviderItem struct {
	ID          string
	DisplayName string
	HasKey      bool
	KeyPreview  string

	// AvailableModes are the transports the provider can run on: "cli" when
	// its CLI binary is on PATH, "api" when it has a saved key.
	AvailableModes []string
	// ActiveMode is the effective transport: a saved decision ("cli"/"api")
	// wins, otherwise CLI is preferred when available, then API.
	ActiveMode string
	// HasCLI reports whether the provider's CLI binary is on PATH.
	HasCLI bool
}

// Providers is the state of the screen that manages provider credentials.
type Providers struct {
	// Cursor is the selected provider index.
	Cursor int

	// SettingKey is true when entering a key for a provider.
	SettingKey bool

	// KeyProvider is the provider currently being configured.
	KeyProvider string

	// KeyInput is the input field.
	KeyInput textinput.Model

	// StatusMsg is an informational message.
	StatusMsg string

	// Err holds any last error.
	Err error
}

func (m Model) knownProviders() []ProviderItem {
	keys := make([]ProviderItem, 0, len(credentialProviders))
	for _, id := range credentialProviders {
		desc, ok := governance.Provider(id)
		var name string
		if ok {
			name = desc.DisplayName
		} else {
			name = strings.ToUpper(id)
		}

		hasKey := false
		preview := ""
		if m.Config != nil {
			if key, err := m.Config.GetAPIKey(context.Background(), id); err == nil && key != "" {
				hasKey = true
				if len(key) > 8 {
					preview = key[:4] + "..." + key[len(key)-4:]
				} else {
					preview = "••••••••"
				}
			}
		}

		hasCLI := cliInstalled(id)
		available := availableModes(hasCLI)
		active := activeMode(m, id, hasCLI, available)

		keys = append(keys, ProviderItem{
			ID:             id,
			DisplayName:    name,
			HasKey:         hasKey,
			KeyPreview:     preview,
			AvailableModes: available,
			ActiveMode:     active,
			HasCLI:         hasCLI,
		})
	}
	return keys
}

// cliBinaryFor maps a provider id to the system CLI binary whose presence on
// PATH means the provider can run in local CLI mode (free, no API key).
var cliBinaryFor = governance.CLIBinaryFor

// cliInstalled reports whether the CLI binary of a provider is available.
// It is a package-level variable so tests can replace it and stay hermetic.
var cliInstalled = defaultCLIInstalled

// defaultCLIInstalled answers with the same resolution the runtime adapter uses,
// so the badge on the screen and the transport that runs never disagree: mcode
// and opencode are also searched in the standard folders of the home directory,
// not only in PATH. The other providers are looked up in PATH.
func defaultCLIInstalled(providerID string) bool {
	switch providerID {
	case governance.ProviderMiniMax:
		_, err := mcode.New().ResolveBinary()
		return err == nil
	case governance.ProviderOpenCode:
		_, err := opencode.New().ResolveBinary()
		return err == nil
	case governance.ProviderJunie:
		_, err := junie.New().ResolveBinary()
		return err == nil
	}
	binary, ok := cliBinaryFor[providerID]
	if !ok {
		return false
	}
	_, err := exec.LookPath(binary)
	return err == nil
}

// availableModes lists the transports the provider can run on.
// "api" is always offered: a provider that supports API consumption can be
// switched to api even before a key is saved — [Enter] then lets the person
// enter it. "cli" appears only when the provider's CLI binary is on PATH.
func availableModes(hasCLI bool) []string {
	var out []string
	if hasCLI {
		out = append(out, "cli")
	}
	out = append(out, "api")
	return out
}

// activeMode resolves the effective transport using governance.EffectiveMode.
func activeMode(m Model, providerID string, hasCLI bool, available []string) string {
	var saved string
	if m.Config != nil {
		if s, err := m.Config.GetProviderMode(context.Background(), providerID); err == nil {
			saved = s
		}
	}
	return governance.EffectiveMode(saved, hasCLI, available)
}

func (m Model) updateProviders(msg tea.Msg) (tea.Model, tea.Cmd) {
	providers := m.knownProviders()

	switch msg := msg.(type) {
	case keySavedMsg:
		m.Providers.SettingKey = false
		m.Providers.KeyInput.Reset()
		if msg.err != nil {
			m.Providers.Err = msg.err
			m.Providers.StatusMsg = "Error al actualizar credencial: " + msg.err.Error()
		} else {
			m.Providers.StatusMsg = fmt.Sprintf("Credencial de %s actualizada exitosamente.", strings.ToUpper(msg.provider))
		}
		return m, tea.Batch(m.machineStateCmd(), m.modelsCmd())

	case tea.KeyMsg:
		if m.Providers.SettingKey {
			switch msg.String() {
			case "esc":
				m.Providers.SettingKey = false
				m.Providers.KeyInput.Reset()
				return m, nil
			case "enter":
				val := strings.TrimSpace(m.Providers.KeyInput.Value())
				if val != "" {
					return m, m.saveKeyCmd(m.Providers.KeyProvider, val)
				}
				m.Providers.SettingKey = false
				return m, nil
			}
			var cmd tea.Cmd
			m.Providers.KeyInput, cmd = m.Providers.KeyInput.Update(msg)
			return m, cmd
		}

		switch msg.String() {
		case "esc":
			m.popScreen()
			m.Providers = Providers{}
			return m, nil
		case "up", "k":
			if m.Providers.Cursor > 0 {
				m.Providers.Cursor--
			}
			return m, nil
		case "down", "j":
			if m.Providers.Cursor < len(providers)-1 {
				m.Providers.Cursor++
			}
			return m, nil
		case "enter":
			if m.Providers.Cursor >= 0 && m.Providers.Cursor < len(providers) {
				return m.startProviderKeyInput(providers[m.Providers.Cursor].ID)
			}
		case "x", "del", "backspace":
			if m.Providers.Cursor >= 0 && m.Providers.Cursor < len(providers) {
				target := providers[m.Providers.Cursor]
				if target.HasKey {
					return m, m.deleteKeyCmd(target.ID)
				}
			}
		case " ", "space", "m":
			if m.Providers.Cursor >= 0 && m.Providers.Cursor < len(providers) && m.Config != nil {
				target := providers[m.Providers.Cursor]
				switch len(target.AvailableModes) {
				case 0:
					m.Providers.StatusMsg = fmt.Sprintf("%s sin modo de transporte disponible", strings.ToUpper(target.ID))
				case 1:
					m.Providers.StatusMsg = fmt.Sprintf("%s solo admite %s", strings.ToUpper(target.ID), target.AvailableModes[0])
				default:
					newMode := "api"
					if target.ActiveMode == "api" {
						newMode = "cli"
					}
					if err := m.Config.SetProviderMode(context.Background(), target.ID, newMode); err != nil {
						m.Providers.Err = err
						m.Providers.StatusMsg = "Error al cambiar modo: " + err.Error()
					} else {
						m.Providers.StatusMsg = fmt.Sprintf("Modo de %s: %s", strings.ToUpper(target.ID), newMode)
					}
				}
			}
		case "1":
			return m.startProviderKeyInput("gemini")
		case "2":
			return m.startProviderKeyInput("claude")
		case "3":
			return m.startProviderKeyInput("openai")
		case "4":
			return m.startProviderKeyInput("minimax")
		}
	}

	return m, nil
}

func (m *Model) startProviderKeyInput(provider string) (tea.Model, tea.Cmd) {
	ti := textinput.New()
	ti.Placeholder = fmt.Sprintf("Pega tu API Key de %s aquí...", strings.ToUpper(provider))
	ti.EchoMode = textinput.EchoPassword
	ti.EchoCharacter = '•'
	ti.Focus()
	ti.Width = 60

	m.Providers.SettingKey = true
	m.Providers.KeyProvider = provider
	m.Providers.KeyInput = ti
	return *m, ti.Focus()
}

func (m Model) viewProviders() string {
	if m.Providers.SettingKey {
		lines := []string{
			title("pandorx — Configurar API Key"),
			"",
			subtitle(fmt.Sprintf("Proveedor: %s", strings.ToUpper(m.Providers.KeyProvider))),
			body("La clave se guardará en la configuración local de pandorx de forma segura."),
			"",
			m.Providers.KeyInput.View(),
			"",
			hint("enter guardar credencial  esc cancelar"),
		}
		return join(lines...)
	}

	w := viewWidth - 4
	if w < 40 {
		w = 40
	}

	lines := []string{
		title("pandorx — Gestión de Proveedores y Credenciales"),
		"",
		body("Configura el transporte de cada proveedor: CLI local (gratuito, sin clave) o API Key directa."),
		"",
	}

	providers := m.knownProviders()
	var providerLines []string
	for i, p := range providers {
		cursor := "  "
		if i == m.Providers.Cursor {
			cursor = "> "
		}

		var modeBadge string
		switch p.ActiveMode {
		case "cli":
			desc, ok := governance.Provider(p.ID)
			if ok && desc.CLIBinary != "" {
				modeBadge = success("[Modo: CLI (" + desc.CLIBinary + ")]")
			} else {
				modeBadge = hint("[Modo: CLI]")
			}
		case "api":
			modeBadge = hint("[Modo: API Key (" + p.KeyPreview + ")]")
		default:
			modeBadge = hint("[Modo: —]")
		}

		providerLines = append(providerLines, fmt.Sprintf("%s%-35s %s", cursor, bold(p.DisplayName), modeBadge))
	}

	providersPanel := panelStyle.Width(w).Render(join(providerLines...))
	lines = append(lines, providersPanel, "")

	if m.Providers.StatusMsg != "" {
		lines = append(lines, hint(m.Providers.StatusMsg), "")
	}

	footer := fmt.Sprintf("%s %s   %s %s   %s %s   %s %s   %s %s",
		keyCapStyle.Render("[↑/↓]"), hintStyle.Render("elegir"),
		keyCapStyle.Render("[Space]"), hintStyle.Render("alternar modo (CLI/API)"),
		keyCapStyle.Render("[Enter]"), hintStyle.Render("configurar key"),
		keyCapStyle.Render("[x]"), hintStyle.Render("borrar"),
		keyCapStyle.Render("[Esc]"), hintStyle.Render("volver"),
	)
	lines = append(lines, footer)
	return join(lines...)
}
