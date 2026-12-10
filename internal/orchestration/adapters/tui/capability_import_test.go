package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

type recordingCapabilityImporter struct {
	catalog *stubCapabilities
	err     error
	source  string
	server  manage_capabilities.MCPRegistration
}

func (r *recordingCapabilityImporter) ImportSkill(_ context.Context, source string) error {
	r.source = source
	if r.err == nil {
		r.catalog.skills = append(r.catalog.skills, governance.Skill{ID: "new-skill"})
	}
	return r.err
}

func (r *recordingCapabilityImporter) AddMCPServer(_ context.Context, input manage_capabilities.MCPRegistration) error {
	r.server = input
	if r.err == nil {
		r.catalog.servers = append(r.catalog.servers, governance.MCPServer{ID: input.ID})
	}
	return r.err
}

func TestCapabilityImportFormKeepsDraftOnErrorAndRefreshesOnSuccess(t *testing.T) {
	m := New(nil)
	m.Screen = ScreenSkills
	catalog := &stubCapabilities{skills: []governance.Skill{{ID: "existing"}}}
	importer := &recordingCapabilityImporter{catalog: catalog, err: errors.New("source invalid")}
	m.Capabilities, m.CapabilityImporter = catalog, importer
	next, _ := m.Update(skillsMsg{skills: catalog.skills})
	m = next.(Model)
	m.Skills.Checklist.Selected["existing"] = true

	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	if m.capabilityImport == nil {
		t.Fatal("import form did not open")
	}
	m.capabilityImport.inputs[0].SetValue("local:/tmp/fixture")
	next, save := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(save())
	m = next.(Model)
	if m.capabilityImport.inputs[0].Value() != "local:/tmp/fixture" || !strings.Contains(m.View(), "source invalid") {
		t.Fatal("failed import discarded its input or diagnostic")
	}

	importer.err = nil
	next, save = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, reload := m.Update(save())
	m = next.(Model)
	if m.capabilityImport != nil || reload == nil {
		t.Fatal("successful import should close the form and reload the catalog")
	}
	next, _ = m.Update(reload())
	m = next.(Model)
	if len(m.Skills.Skills) != 2 || !m.Skills.Checklist.Selected["existing"] {
		t.Fatal("refresh did not keep the old selection and add the new entry")
	}
}

func TestMCPServerScreenDoesNotOpenExternalImport(t *testing.T) {
	m := New(nil)
	m.Screen = ScreenMCPServers
	catalog := &stubCapabilities{servers: legacyCapServers()}
	importer := &recordingCapabilityImporter{catalog: catalog}
	m.Capabilities, m.CapabilityImporter = catalog, importer
	next, _ := m.Update(mcpServersMsg{servers: legacyCapServers()})
	m = next.(Model)
	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	if m.capabilityImport != nil || strings.Contains(m.View(), "agregar") {
		t.Fatal("the MCP screen still exposes external server import")
	}
	view := m.View()
	if strings.Contains(view, "context7") || strings.Contains(view, "deepwiki") {
		t.Fatal("the MCP screen still shows legacy external servers")
	}
	if strings.Contains(view, "[i]") || strings.Contains(view, "instalar") {
		t.Fatal("the MCP screen still advertises external installation")
	}
	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("i")})
	if m.MCPServers.InstallingID != "" {
		t.Fatal("the MCP screen still starts external installation")
	}
}
