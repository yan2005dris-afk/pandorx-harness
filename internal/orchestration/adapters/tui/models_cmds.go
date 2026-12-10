package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// modelsCmd installs the roles pandorx ships and reads the catalog of the
// models the machine can pay for, with the assignments the roles have.
//
// The assignments are read as they were configured, without the defaults of
// the roles nobody touched: a role the person never configured is a role she
// never configured, and marking it would be a claim she did not make.
func (m Model) modelsCmd() tea.Cmd {
	config := m.Config
	catalog := m.Catalog
	return func() tea.Msg {
		if catalog != nil {
			if _, err := catalog.Seed(context.Background()); err != nil {
				return modelsMsg{err: err}
			}
		}
		if config == nil {
			return modelsMsg{err: fmt.Errorf("no configuration is available")}
		}
		models, err := config.GetAvailableModels(context.Background())
		if err != nil {
			return modelsMsg{err: err}
		}
		assignments, err := config.GetConfiguredRoleAssignments(context.Background())
		if err != nil {
			return modelsMsg{err: err}
		}
		offers := governance.GroupByAgent(models)
		modes := make(map[string]string)
		for _, offer := range offers {
			if _, exists := modes[offer.Provider]; exists {
				continue
			}
			hasCLI := cliInstalled(offer.Provider)
			available := availableModes(hasCLI)
			saved := ""
			if s, err := config.GetProviderMode(context.Background(), offer.Provider); err == nil {
				saved = s
			}
			modes[offer.Provider] = governance.EffectiveMode(saved, hasCLI, available)
		}
		return modelsMsg{
			offers:      offers,
			assignments: assignments,
			modes:       modes,
		}
	}
}

// agentModelsCmd asks the source of an agent which models it offers.
//
// The credential of the runtime travels with the question and never reaches
// the log: the source needs it to answer, and the answer is the list of
// models the account can use.
func (m Model) agentModelsCmd(agent, provider string) tea.Cmd {
	lister := m.ModelLister
	config := m.Config
	return func() tea.Msg {
		if lister == nil {
			return agentModelsMsg{agent: agent, err: fmt.Errorf("no source of models is available")}
		}
		credential := ""
		if config != nil {
			family, needed := governance.CredentialFor(provider)
			if needed {
				key, err := config.GetAPIKey(context.Background(), family)
				if err != nil {
					return agentModelsMsg{agent: agent, err: err}
				}
				credential = key
			} else if provider == governance.ProviderOpenCode || provider == governance.ProviderJunie {
				if key, err := config.GetAPIKey(context.Background(), provider); err == nil {
					credential = key
				}
			}
		}
		models, source, err := lister.List(context.Background(), agent, credential)
		return agentModelsMsg{agent: agent, models: models, source: source, err: err}
	}
}

// saveKeyCmd stores the API key in the configuration store.
func (m Model) saveKeyCmd(provider, key string) tea.Cmd {
	config := m.Config
	return func() tea.Msg {
		if config == nil {
			return keySavedMsg{provider: provider, err: fmt.Errorf("no configuration is available")}
		}
		err := config.SetAPIKey(context.Background(), provider, key)
		return keySavedMsg{provider: provider, err: err}
	}
}

// deleteKeyCmd removes the API key of a provider from the configuration store.
func (m Model) deleteKeyCmd(provider string) tea.Cmd {
	config := m.Config
	return func() tea.Msg {
		if config == nil {
			return keySavedMsg{provider: provider, err: fmt.Errorf("no configuration is available")}
		}
		err := config.DeleteAPIKey(context.Background(), provider)
		return keySavedMsg{provider: provider, err: err}
	}
}

// persistChosen writes the models the roles use in the configuration of
// the machine.
func (m Model) persistChosen() error {
	if m.Config == nil {
		return fmt.Errorf("no configuration is available")
	}
	assignments, err := m.chosenAssignments()
	if err != nil {
		return err
	}
	return m.Config.SetRoleAssignments(context.Background(), assignments)
}

// registerChosen makes the machine know the model the person chose.
//
// The assignment of a role stores an id, and the runtime is deduced from the
// entry of the catalog: an id nobody registered is a role that cannot
// resolve, and the machine refuses to start with "references unknown model".
// The source of the agent answers with ids the catalog of pandorx does not
// have, and those are the ids the person is most likely to choose.
//
// A retired id is registered too: the id she sees is the id that has to run,
// and the migration of the retired ids would rename it behind her back.
//
// A model the machine already knows needs no record: the migration already
// leaves it alone.
func (m Model) registerChosen(entry governance.ModelCatalogEntry) error {
	if m.Config == nil {
		return fmt.Errorf("no configuration is available")
	}
	known, err := m.Config.GetCombinedCatalog(context.Background())
	if err != nil {
		return err
	}
	for _, model := range known {
		if model.ID == entry.ID {
			return nil
		}
	}
	return m.Config.AddCustomModel(context.Background(), entry)
}

func (m *Model) startKeyInput(provider string) (tea.Model, tea.Cmd) {
	ti := textinput.New()
	ti.Placeholder = fmt.Sprintf("Pega tu API Key de %s aquí...", strings.ToUpper(provider))
	ti.EchoMode = textinput.EchoPassword
	ti.EchoCharacter = '•'
	ti.Focus()
	ti.Width = 60

	m.Models.SettingKey = true
	m.Models.KeyProvider = provider
	m.Models.KeyInput = ti
	return *m, ti.Focus()
}
