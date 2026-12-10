package tui

import (
	"context"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
)

type CapabilityImporter interface {
	ImportSkill(context.Context, string) error
	AddMCPServer(context.Context, manage_capabilities.MCPRegistration) error
}

type capabilityImportForm struct {
	mcp    bool
	inputs []textinput.Model
	labels []string
	focus  int
	busy   bool
	err    error
}

type capabilityImportedMsg struct{ err error }

func (m Model) openCapabilityImport(mcp bool) (tea.Model, tea.Cmd) {
	form := &capabilityImportForm{mcp: mcp}
	if mcp {
		form.labels = []string{"ID", "Transporte (stdio, http, sse)", "Comando (stdio)", "URL (HTTP/SSE)", "Comando de instalación (opcional)", "Descripción (opcional)"}
	} else {
		form.labels = []string{"Fuente de la skill"}
	}
	for range form.labels {
		input := textinput.New()
		input.Width = min(68, max(20, m.Width-10))
		form.inputs = append(form.inputs, input)
	}
	if mcp {
		form.inputs[1].SetValue("stdio")
	} else {
		form.inputs[0].Placeholder = "github:owner/repo/subpath o ruta local"
	}
	m.capabilityImport = form
	return m, form.inputs[0].Focus()
}

func (m Model) updateCapabilityImport(msg tea.Msg) (tea.Model, tea.Cmd) {
	form := m.capabilityImport
	switch msg := msg.(type) {
	case capabilityImportedMsg:
		if msg.err != nil {
			form.busy = false
			form.err = msg.err
			return m, form.inputs[form.focus].Focus()
		}
		m.capabilityImport = nil
		if form.mcp {
			return m, m.mcpServersCmd()
		}
		return m, m.skillsCmd()
	case tea.KeyMsg:
		if form.busy {
			return m, nil
		}
		switch msg.String() {
		case "esc":
			m.capabilityImport = nil
			return m, nil
		case "tab", "shift+tab":
			step := 1
			if msg.String() == "shift+tab" {
				step = -1
			}
			form.inputs[form.focus].Blur()
			form.focus = (form.focus + step + len(form.inputs)) % len(form.inputs)
			return m, form.inputs[form.focus].Focus()
		case "enter":
			importer := m.CapabilityImporter
			values := make([]string, len(form.inputs))
			for i, input := range form.inputs {
				values[i] = strings.TrimSpace(input.Value())
			}
			form.busy, form.err = true, nil
			form.inputs[form.focus].Blur()
			mcp := form.mcp
			return m, func() tea.Msg {
				ctx := context.Background()
				if mcp {
					return capabilityImportedMsg{importer.AddMCPServer(ctx, manage_capabilities.MCPRegistration{
						ID: values[0], Transport: values[1], Command: values[2], URL: values[3],
						Install: values[4], Description: values[5],
					})}
				}
				return capabilityImportedMsg{importer.ImportSkill(ctx, values[0])}
			}
		}
	}
	if form.busy {
		return m, nil
	}
	var cmd tea.Cmd
	form.inputs[form.focus], cmd = form.inputs[form.focus].Update(msg)
	return m, cmd
}

func (m Model) viewCapabilityImport() string {
	form := m.capabilityImport
	heading := "Agregar skill"
	if form.mcp {
		heading = "Agregar servidor MCP"
	}
	lines := []string{title(heading), ""}
	for i, label := range form.labels {
		lines = append(lines, body(label), form.inputs[i].View())
	}
	if form.err != nil {
		lines = append(lines, "", errorText(form.err.Error()))
	}
	if form.busy {
		return join(append(lines, "", hint("Guardando en el catálogo..."))...)
	}
	if form.mcp {
		lines = append(lines, "", keyFooter("[Tab]", "siguiente campo", "[Enter]", "guardar", "[Esc]", "cancelar"))
	} else {
		lines = append(lines, "", keyFooter("[Enter]", "importar", "[Esc]", "cancelar"))
	}
	return join(lines...)
}
