package tui

import (
	"fmt"
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// viewModels renders the models screen.
func (m Model) viewModels() string {
	if m.Models.Err != nil {
		return renderShell(
			m.modelsTitle(),
			m.breadcrumbs(),
			renderCallout("error", m.Models.Err.Error(), m.Width),
			m.modelsFooter(),
			m.Width,
		)
	}

	// View when entering an API Key directly
	if m.Models.SettingKey {
		bodyContent := join(
			subtitle(fmt.Sprintf("Proveedor: %s", strings.ToUpper(m.Models.KeyProvider))),
			bodyStyle.Width(effectiveWidth(m.Width)-2).Render("La clave se guardará en la configuración local de pandorx de forma segura."),
			"",
			m.Models.KeyInput.View(),
		)
		footer := renderFooter([]keyBind{
			{Key: "Enter", Label: "guardar credencial"},
			{Key: "Esc", Label: "cancelar"},
		}, m.Width)
		return renderShell("pandorx — Configurar API Key", m.breadcrumbs("API Key"), bodyContent, footer, m.Width)
	}

	// When no models are available, the screen says why: a model nobody can
	// pay for is a model nobody can run.
	if len(m.Models.Offers) == 0 {
		callout := renderCallout("empty", "No hay modelos disponibles porque aún no tienes credenciales activas.\nConfigura las API Keys primero en la pantalla de Proveedores y Credenciales.", m.Width)
		footer := renderFooter([]keyBind{
			{Key: "p", Label: "ir a Proveedores"},
			{Key: "Esc", Label: "volver al menú"},
		}, m.Width)
		return renderShell(m.modelsTitle(), m.breadcrumbs(), callout, footer, m.Width)
	}

	switch m.Models.Level {
	case modelsLevelAgents:
		return m.viewModelAgents()
	case modelsLevelModels:
		return m.viewModelModels()
	case modelsLevelEffort:
		return m.viewModelEffort()
	default:
		return m.viewModelRoles()
	}
}

// renderModelRow renders a single selectable row inside a models panel without
// double-wrapping.
func renderModelRow(text string, selected bool, iw int) string {
	if selected {
		return selectedRowStyle.Width(iw).Render("> " + text)
	}
	return bodyStyle.Width(iw).Render("  " + text)
}

// viewModelRoles renders the checklist of the roles.
func (m Model) viewModelRoles() string {
	pw := panelWidth(m.Width)
	iw := innerWidth(m.Width)

	role := m.currentRole()
	var roleLines []string
	for i, name := range modelRoles {
		roleLines = append(roleLines, renderModelRow(roleLineText(name, m.roleModel(name)), i == m.Models.Role, iw))
	}
	overrideBadge := badgeMuted("[OFF]")
	if m.Models.AllowModelOverride {
		overrideBadge = badgeSuccess("[ON]")
	}
	roleLines = append(roleLines, "", fmt.Sprintf("  MCP Model Override: %s %s", overrideBadge, subtleStyle.Render("(tecla 'o' para alternar)")))

	bodyContent := join(
		subtitle("Configurando Rol: "+bold(roleDescriptions[role])),
		hintStyle.Width(effectiveWidth(m.Width)-2).Render("El evaluador determinista del sandbox es externo a los roles configurables."),
		"",
		panelStyle.Width(pw).Render(join(roleLines...)),
	)
	return renderShell(m.modelsTitle(), m.breadcrumbs(), bodyContent, m.modelsFooter(), m.Width)
}

// viewModelAgents renders the checklist of the agents of the role.
func (m Model) viewModelAgents() string {
	pw := panelWidth(m.Width)
	iw := innerWidth(m.Width)

	total := len(m.Models.Offers)
	_, start, end := window(m.Models.Agent, m.Models.AgentOffset, total, m.modelsVisibleRows())
	var agentLines []string
	if start > 0 {
		agentLines = append(agentLines, subtleStyle.Render(fmt.Sprintf("  ↑ %d más arriba", start)))
	}
	for i := start; i < end; i++ {
		offer := m.Models.Offers[i]
		mode := ""
		if m.Models.Modes != nil {
			mode = m.Models.Modes[offer.Provider]
		}
		agentLines = append(agentLines, renderModelRow(agentOfferLineText(offer, m.agentHoldsTheRoleModel(offer), mode), i == m.Models.Agent, iw))
	}
	if end < total {
		agentLines = append(agentLines, subtleStyle.Render(fmt.Sprintf("  ↓ %d más abajo", total-end)))
	}

	bodyContent := join(
		subtitle("Configurando Rol: "+bold(roleDescriptions[m.currentRole()])),
		hintStyle.Width(effectiveWidth(m.Width)-2).Render("Elige el agente que va a correr este rol."),
		"",
		panelStyle.Width(pw).Render(join(agentLines...)),
	)
	return renderShell(m.modelsTitle(), m.breadcrumbs(m.currentRole()), bodyContent, m.modelsFooter(), m.Width)
}

// viewModelModels renders the checklist of the models of the agent.
func (m Model) viewModelModels() string {
	pw := panelWidth(m.Width)
	iw := innerWidth(m.Width)

	offer, ok := m.currentOffer()
	if !ok {
		return renderShell(m.modelsTitle(), m.breadcrumbs(), renderCallout("error", "no hay agente elegido", m.Width), m.modelsFooter(), m.Width)
	}
	headerLines := []string{
		subtitle("Rol: " + bold(m.currentRole()) + "  ·  Agente: " + bold(offer.Agent)),
		hintStyle.Width(effectiveWidth(m.Width) - 2).Render("Elige el modelo de este agente."),
		"",
	}
	if m.Models.Consulting {
		headerLines = append(headerLines, renderCallout("loading", "Consultando a "+offer.DisplayName+"…", m.Width))
		return renderShell(m.modelsTitle(), m.breadcrumbs(m.currentRole(), offer.Agent), join(headerLines...), m.modelsFooter(), m.Width)
	}

	// Filter search box
	filterView := m.Models.Filter.View()
	if !m.Models.Filtering && m.Models.Filter.Value() == "" {
		filterView = subtleStyle.Render("presiona [/] para filtrar modelos...")
	}
	headerLines = append(headerLines, "  "+filterView, "")

	chosen := m.Models.Chosen[m.currentRole()]
	grouped := m.filteredGroupedModels()
	total := len(grouped)
	_, start, end := window(m.Models.Model, m.Models.ModelOffset, total, m.modelsVisibleRows())
	var modelLines []string
	if start > 0 {
		modelLines = append(modelLines, subtleStyle.Render(fmt.Sprintf("  ↑ %d más arriba", start)))
	}
	for i := start; i < end; i++ {
		gm := grouped[i]
		isChosen := (gm.BaseID == chosen || gm.Entry.ID == chosen)
		if !isChosen {
			for _, eff := range gm.Efforts {
				if eff.Entry.ID == chosen {
					isChosen = true
					break
				}
			}
		}
		modelLines = append(modelLines, renderModelRow(groupedModelLineText(gm, isChosen, chosen), i == m.Models.Model, iw))
	}
	if end < total {
		modelLines = append(modelLines, subtleStyle.Render(fmt.Sprintf("  ↓ %d más abajo", total-end)))
	}
	if total > end-start || m.Models.Filter.Value() != "" {
		filterNote := ""
		if m.Models.Filter.Value() != "" {
			filterNote = " (filtrados)"
		}
		modelLines = append(modelLines, "", hintStyle.Render(fmt.Sprintf("  %d/%d modelos%s", m.Models.Model+1, total, filterNote)))
	}
	headerLines = append(headerLines, panelStyle.Width(pw).Render(join(modelLines...)))
	if origin := m.modelsOrigin(); origin != "" {
		headerLines = append(headerLines, "", hintStyle.Width(effectiveWidth(m.Width)-2).Render(origin))
	}
	return renderShell(m.modelsTitle(), m.breadcrumbs(m.currentRole(), offer.Agent), join(headerLines...), m.modelsFooter(), m.Width)
}

// viewModelEffort renders the checklist of effort levels for a grouped model.
func (m Model) viewModelEffort() string {
	pw := panelWidth(m.Width)
	iw := innerWidth(m.Width)

	gm, ok := m.selectedGroupedModel()
	if !ok {
		return renderShell(m.modelsTitle(), m.breadcrumbs(), renderCallout("error", "no hay modelo elegido", m.Width), m.modelsFooter(), m.Width)
	}

	chosen := m.Models.Chosen[m.currentRole()]
	var effortLines []string
	for i, eff := range gm.Efforts {
		box := "[ ]"
		if eff.Entry.ID == chosen {
			box = "[x]"
		}
		row := fmt.Sprintf("%s %-10s  (id: %s)", box, strings.ToUpper(eff.Level), eff.Entry.ID)
		effortLines = append(effortLines, renderModelRow(row, i == m.Models.Effort, iw))
	}

	bodyContent := join(
		subtitle(fmt.Sprintf("Rol: %s  ·  Modelo: %s", bold(m.currentRole()), bold(gm.BaseID))),
		hintStyle.Width(effectiveWidth(m.Width)-2).Render("Elige el nivel de razonamiento / esfuerzo (effort) para este modelo."),
		"",
		panelStyle.Width(pw).Render(join(effortLines...)),
	)
	return renderShell(m.modelsTitle(), m.breadcrumbs(m.currentRole(), gm.BaseID), bodyContent, m.modelsFooter(), m.Width)
}

// modelsTitle returns the title of the models screen. Roles are authored in
// the machine store, so the screen presents the unified configuration
// regardless of the underlying scope.
func (m Model) modelsTitle() string {
	return "pandorx - roles y modelos"
}

// modelsOrigin says where the models of the agent came from.
//
// A list without an origin said is a list the person cannot trust: the
// models of a provider are the ones it serves to her account, and the
// catalog of pandorx is a portrait of the past.
func (m Model) modelsOrigin() string {
	if m.Models.Source.Label == "" {
		return ""
	}
	if m.Models.Source.Live {
		return "modelos: " + m.Models.Source.Label
	}
	// The list on screen is the catalog of pandorx: either the source did
	// not answer, or the catalog was reloaded under the person.
	if m.Models.SourceErr != nil {
		return "modelos: catálogo de pandorx (la consulta no respondió: " + m.Models.SourceErr.Error() + ")"
	}
	return "modelos: " + m.Models.Source.Label
}

// modelsFooter returns the styled keycaps footer for the current models level,
// rendered through the shared renderFooter helper.
func (m Model) modelsFooter() string {
	switch m.Models.Level {
	case modelsLevelAgents:
		return renderFooter([]keyBind{
			{Key: "↑/↓", Label: "elegir agente"},
			{Key: "Enter", Label: "elegir modelo"},
			{Key: "Esc", Label: "volver a los roles"},
		}, m.Width)
	case modelsLevelModels:
		return renderFooter([]keyBind{
			{Key: "↑/↓", Label: "elegir modelo"},
			{Key: "/", Label: "filtrar"},
			{Key: "Enter", Label: "seleccionar"},
			{Key: "x", Label: "quitar credencial"},
			{Key: "Esc", Label: "volver a los agentes"},
		}, m.Width)
	case modelsLevelEffort:
		return renderFooter([]keyBind{
			{Key: "↑/↓", Label: "elegir esfuerzo"},
			{Key: "Enter", Label: "confirmar"},
			{Key: "Esc", Label: "volver a los modelos"},
		}, m.Width)
	default:
		return renderFooter([]keyBind{
			{Key: "↑/↓", Label: "elegir rol"},
			{Key: "Enter", Label: "elegir agente"},
			{Key: "o", Label: "toggle override"},
			{Key: "P", Label: "proveedores"},
			{Key: "Esc", Label: "volver"},
		}, m.Width)
	}
}

// roleLineText builds the plain text of one role row.
func roleLineText(role, model string) string {
	box := "[ ]"
	if model != "" {
		box = "[x]"
	}
	line := box + " " + role
	if model != "" {
		line += "  (activo; " + model + ")"
	}
	return line
}

// roleLine renders one role: the box that says it has a model, and the model
// it has.
func roleLine(role, model string) string {
	return body(roleLineText(role, model))
}

// agentOfferLineText builds the text of one agent row with styled [CLI]/[API]
// transport badge.
func agentOfferLineText(offer governance.AgentOffer, holds bool, mode string) string {
	box := "[ ]"
	if holds {
		box = "[x]"
	}
	line := box + " " + offer.Agent + "  (" + offer.DisplayName + ")"
	if governance.HasTransportAlternative(offer.Provider) && mode != "" {
		upper := strings.ToUpper(mode)
		if upper == "API" {
			line += " " + badgeSuccess("["+upper+"]")
		} else {
			line += " " + badge("["+upper+"]")
		}
	}
	if !governance.RuntimeHasAdapter(offer.Provider) {
		line += "  sin adapter de ejecución"
	}
	return line
}

// agentOfferLine renders one agent: the box that says it runs the model of
// the role, the name the person reads, and its effective transport mode [CLI] or [API]
// if the provider has an alternative transport.
func agentOfferLine(offer governance.AgentOffer, holds bool, mode string) string {
	return body(agentOfferLineText(offer, holds, mode))
}

// isRedundantDisplayName checks if the display name is effectively the same
// as the model ID (ignoring casing, dashes vs spaces, and dots).
// E.g.: "gemini-4-neon" vs "Gemini 4 Neon", or "claude-opus-5-5" vs "Claude Opus 5.5".
func isRedundantDisplayName(baseID, displayName string) bool {
	if displayName == "" {
		return true
	}
	normID := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(baseID, "-", " "), ".", " "))
	normName := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(displayName, "-", " "), ".", " "))
	return strings.TrimSpace(normID) == strings.TrimSpace(normName)
}

// groupedModelLineText builds the text of one grouped model row.
func groupedModelLineText(gm GroupedModel, chosen bool, currentRoleModel string) string {
	box := "[ ]"
	if chosen {
		box = "[x]"
	}
	line := box + " " + gm.BaseID
	if !isRedundantDisplayName(gm.BaseID, gm.DisplayName) {
		line += "  — " + gm.DisplayName
	}
	if gm.HasEfforts() {
		var effortLabels []string
		for _, eff := range gm.Efforts {
			if eff.Entry.ID == currentRoleModel {
				effortLabels = append(effortLabels, "["+eff.Level+"]")
			} else {
				effortLabels = append(effortLabels, eff.Level)
			}
		}
		line += "  (efforts: " + strings.Join(effortLabels, ", ") + ")"
	} else if strings.Contains(strings.ToLower(gm.DisplayName), "gratis") {
		line += "  (Gratis)"
	}
	return line
}

// groupedModelLine renders one grouped model in the checklist.
func groupedModelLine(gm GroupedModel, chosen bool, currentRoleModel string) string {
	return body(groupedModelLineText(gm, chosen, currentRoleModel))
}

// modelLine renders one model: the box that says the role uses it, its
// identifier (which is the identifier the runtime receives), and its display
// label when it adds helpful context (such as "(Gratis)" for free models).
func modelLine(entry governance.ModelCatalogEntry, chosen bool) string {
	box := "[ ]"
	if chosen {
		box = "[x]"
	}
	line := box + " " + entry.ID
	if entry.DisplayName != "" && entry.DisplayName != entry.ID && strings.Contains(strings.ToLower(entry.DisplayName), "gratis") {
		line += "  — " + entry.DisplayName
	}
	return body(line)
}
