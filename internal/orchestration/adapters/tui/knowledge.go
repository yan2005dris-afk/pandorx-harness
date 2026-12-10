package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	projectcontext7 "github.com/yan2005dris-afk/pandorx/internal/project/adapters/context7"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// KnowledgeEntry is the read-only summary of one entry in the global knowledge database.
type KnowledgeEntry struct {
	ID        string
	Title     string
	Kind      string
	Topic     string
	Category  string
	SourceURL string
	Content   string
	UpdatedAt time.Time
}

// KnowledgeHub is the state of the global knowledge screen.
type KnowledgeHub struct {
	Picker       Picker
	Items        []KnowledgeEntry
	Loading      bool
	Seeding      bool
	Detail       bool
	DetailOffset int
	Status       string
	StatusIsErr  bool
	Err          error
}

type knowledgeLoadedMsg struct {
	items []KnowledgeEntry
	err   error
}

type knowledgeSeededMsg struct {
	res knowledge.SeedResult
	err error
}

var (
	listKnowledgeFunc = ListKnowledge
	seedKnowledgeFunc = defaultSeedKnowledge
)

func defaultSeedKnowledge(ctx context.Context) (knowledge.SeedResult, error) {
	db, err := platsqlite.Open(storage.KnowledgeDBPath(), platsqlite.ScopeKnowledge)
	if err != nil {
		return knowledge.SeedResult{}, fmt.Errorf("abrir base de conocimiento: %w", err)
	}
	defer db.Close()

	if err := projectsqlite.SeedKnowledge(ctx, db.DB); err != nil {
		return knowledge.SeedResult{}, fmt.Errorf("inicializar temas: %w", err)
	}
	seeder := knowledge.NewSeeder(projectsqlite.NewDocStoreSQLite(db), projectcontext7.New())
	return seeder.Seed(ctx, knowledge.SeedRequest{})
}

// ListKnowledge reads entries from the global knowledge SQLite database without
// creating or migrating any files.
func ListKnowledge() ([]KnowledgeEntry, error) {
	return listKnowledgeAt(storage.KnowledgeDBPath())
}

func listKnowledgeAt(dbPath string) ([]KnowledgeEntry, error) {
	if _, err := os.Stat(dbPath); err != nil {
		if os.IsNotExist(err) {
			return []KnowledgeEntry{}, nil
		}
		return nil, fmt.Errorf("read global knowledge: %w", err)
	}

	db, err := platsqlite.OpenReadOnly(dbPath)
	if err != nil {
		return []KnowledgeEntry{}, nil
	}
	defer db.Close()

	if !projectTableExists(db, "knowledge_items") {
		return []KnowledgeEntry{}, nil
	}

	query := `
SELECT ki.id, ki.title, ki.kind, '', '', COALESCE(ki.source_url, ''), COALESCE(ki.payload, ''), CAST(ki.updated_at AS TEXT)
FROM knowledge_items ki
ORDER BY ki.updated_at DESC, ki.title ASC`
	if projectTableExists(db, "knowledge_topics") {
		query = `
SELECT ki.id, ki.title, ki.kind, COALESCE(kt.name, ''), COALESCE(kt.category, ''), COALESCE(ki.source_url, ''), COALESCE(ki.payload, ''), CAST(ki.updated_at AS TEXT)
FROM knowledge_items ki
LEFT JOIN knowledge_topics kt ON kt.id = ki.topic_id
ORDER BY ki.updated_at DESC, ki.title ASC`
	}

	rows, err := db.Query(query)
	if err != nil {
		return []KnowledgeEntry{}, nil
	}
	defer rows.Close()

	entries := make([]KnowledgeEntry, 0)
	for rows.Next() {
		var entry KnowledgeEntry
		var payload, updatedRaw string
		if err := rows.Scan(
			&entry.ID,
			&entry.Title,
			&entry.Kind,
			&entry.Topic,
			&entry.Category,
			&entry.SourceURL,
			&payload,
			&updatedRaw,
		); err != nil {
			continue
		}
		if ts, ok := parseProjectTime(updatedRaw); ok {
			entry.UpdatedAt = ts
		}
		extractKnowledgePayload(&entry, payload)
		entries = append(entries, entry)
	}
	return entries, nil
}

type knowledgePayloadSnippet struct {
	Content  string `json:"content"`
	Problem  string `json:"problem"`
	Solution string `json:"solution"`
	Summary  string `json:"summary"`
	Library  string `json:"library"`
	Topic    string `json:"topic"`
}

func extractKnowledgePayload(entry *KnowledgeEntry, raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		return
	}
	var snippet knowledgePayloadSnippet
	if err := json.Unmarshal([]byte(raw), &snippet); err != nil {
		entry.Content = raw
		return
	}
	if entry.Topic == "" {
		if t := strings.TrimSpace(snippet.Library); t != "" {
			entry.Topic = t
		} else if t := strings.TrimSpace(snippet.Topic); t != "" {
			entry.Topic = t
		}
	}
	switch {
	case strings.TrimSpace(snippet.Content) != "":
		entry.Content = strings.TrimSpace(snippet.Content)
	case strings.TrimSpace(snippet.Problem) != "" || strings.TrimSpace(snippet.Solution) != "":
		var parts []string
		if p := strings.TrimSpace(snippet.Problem); p != "" {
			parts = append(parts, "Problema: "+p)
		}
		if s := strings.TrimSpace(snippet.Solution); s != "" {
			parts = append(parts, "Solución: "+s)
		}
		entry.Content = strings.Join(parts, "\n\n")
	case strings.TrimSpace(snippet.Summary) != "":
		entry.Content = strings.TrimSpace(snippet.Summary)
	}
}

func (m Model) knowledgeCmd() tea.Cmd {
	return func() tea.Msg {
		items, err := listKnowledgeFunc()
		return knowledgeLoadedMsg{items: items, err: err}
	}
}

func (m Model) seedKnowledgeCmd() tea.Cmd {
	return func() tea.Msg {
		res, err := seedKnowledgeFunc(context.Background())
		return knowledgeSeededMsg{res: res, err: err}
	}
}

func (m Model) updateKnowledge(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case knowledgeLoadedMsg:
		m.Knowledge.Items = msg.items
		m.Knowledge.Err = msg.err
		m.Knowledge.Loading = false
		m.Knowledge.Picker = Picker{Options: knowledgePickerOptions(msg.items)}
		return m, nil
	case knowledgeSeededMsg:
		m.Knowledge.Seeding = false
		if msg.err != nil {
			m.Knowledge.Status = "Error al sembrar conocimiento: " + msg.err.Error()
			m.Knowledge.StatusIsErr = true
			return m, nil
		}
		status := fmt.Sprintf("Seed completado: %d sembrados, %d omitidos", len(msg.res.Seeded), len(msg.res.Skipped))
		if len(msg.res.Failed) > 0 {
			status += fmt.Sprintf(", %d con aviso", len(msg.res.Failed))
		}
		m.Knowledge.Status = status
		m.Knowledge.StatusIsErr = len(msg.res.Failed) > 0 && len(msg.res.Seeded) == 0
		m.Knowledge.Loading = true
		return m, m.knowledgeCmd()
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			if m.Knowledge.Detail {
				m.Knowledge.Detail = false
				m.Knowledge.DetailOffset = 0
				return m, nil
			}
			m.popScreen()
		case "s":
			if !m.Knowledge.Detail && !m.Knowledge.Seeding {
				m.Knowledge.Seeding = true
				m.Knowledge.Status = ""
				m.Knowledge.StatusIsErr = false
				return m, m.seedKnowledgeCmd()
			}
		case "enter":
			if !m.Knowledge.Loading && !m.Knowledge.Seeding && m.Knowledge.Err == nil && len(m.Knowledge.Items) > 0 {
				m.Knowledge.Detail = !m.Knowledge.Detail
				m.Knowledge.DetailOffset = 0
			}
		case "up", "k":
			if m.Knowledge.Detail {
				if m.Knowledge.DetailOffset > 0 {
					m.Knowledge.DetailOffset--
				}
			} else {
				m.Knowledge.Picker.Move(-1)
			}
		case "down", "j":
			if m.Knowledge.Detail {
				m.Knowledge.DetailOffset++
			} else {
				m.Knowledge.Picker.Move(1)
			}
		}
	}
	return m, nil
}

func knowledgePickerOptions(entries []KnowledgeEntry) []string {
	options := make([]string, 0, len(entries))
	for _, entry := range entries {
		label := entry.Title
		if label == "" {
			label = entry.ID
		}
		meta := knowledgeEntryMeta(entry)
		if meta != "" {
			options = append(options, fmt.Sprintf("%s · %s", label, meta))
		} else {
			options = append(options, label)
		}
	}
	return options
}

func knowledgeEntryMeta(entry KnowledgeEntry) string {
	var parts []string
	if entry.Topic != "" {
		parts = append(parts, entry.Topic)
	} else if entry.Category != "" {
		parts = append(parts, entry.Category)
	}
	if entry.Kind != "" {
		parts = append(parts, entry.Kind)
	}
	if !entry.UpdatedAt.IsZero() {
		parts = append(parts, formatProjectActivity(entry.UpdatedAt))
	}
	return strings.Join(parts, " · ")
}

func (m Model) viewKnowledgeHub() string {
	pw := panelWidth(m.Width)
	iw := innerWidth(m.Width)

	if m.Knowledge.Detail && m.selectedKnowledge() != nil {
		entry := *m.selectedKnowledge()
		rawDetail := knowledgeDetails(entry, iw)
		maxH := detailMaxHeight(m.Height, 9)
		scrolled, _ := renderScrollableDetail(rawDetail, m.Knowledge.DetailOffset, maxH)
		detailBox := panelStyle.Width(pw).Render(scrolled)
		footer := renderFooter([]keyBind{
			{Key: "↑/↓", Label: "desplazar"},
			{Key: "Enter/Esc", Label: "volver a la lista"},
		}, m.Width)
		return renderShell("Conocimiento global: "+entry.Title, m.breadcrumbs(entry.Title), detailBox, footer, m.Width)
	}

	var bodyParts []string
	if m.Knowledge.Seeding {
		bodyParts = append(bodyParts, renderCallout("loading", "Sembrando conocimiento desde Context7…", m.Width))
	} else if m.Knowledge.Status != "" {
		if m.Knowledge.StatusIsErr {
			bodyParts = append(bodyParts, renderCallout("error", m.Knowledge.Status, m.Width))
		} else {
			bodyParts = append(bodyParts, renderCallout("info", m.Knowledge.Status, m.Width))
		}
	}

	switch {
	case m.Knowledge.Loading:
		bodyParts = append(bodyParts, renderCallout("loading", "Consultando conocimiento global…", m.Width))
	case m.Knowledge.Err != nil:
		bodyParts = append(bodyParts, renderCallout("error", "No se pudo leer el conocimiento global: "+m.Knowledge.Err.Error(), m.Width))
	case len(m.Knowledge.Items) == 0:
		bodyParts = append(bodyParts, renderCallout("empty", "No hay entradas en el conocimiento global.\nPulsa `s` para sembrar desde Context7, o usa `pandorx knowledge seed`, `pandorx knowledge remember` o `pandorx sync-docs`.", m.Width))
	default:
		maxVisible := listMaxVisible(m.Height, 12)
		counter := hintStyle.Width(effectiveWidth(m.Width) - 2).Render(
			fmt.Sprintf("Entradas (%d/%d) · elige una para ver detalles:", m.Knowledge.Picker.Cursor+1, len(m.Knowledge.Items)),
		)
		listBox := panelStyle.Width(pw).Render(renderScrollableList(m.Knowledge.Picker, maxVisible, m.Width))
		bodyParts = append(bodyParts, counter, "", listBox)
	}

	footer := renderFooter([]keyBind{
		{Key: "↑/↓", Label: "elegir"},
		{Key: "Enter", Label: "ver detalle"},
		{Key: "s", Label: "sembrar"},
		{Key: "Esc", Label: "volver"},
	}, m.Width)
	return renderShell("Conocimiento global", m.breadcrumbs(), join(bodyParts...), footer, m.Width)
}

func (m Model) selectedKnowledge() *KnowledgeEntry {
	index := m.Knowledge.Picker.Cursor
	if index < 0 || index >= len(m.Knowledge.Items) {
		return nil
	}
	return &m.Knowledge.Items[index]
}

func knowledgeDetails(entry KnowledgeEntry, width int) string {
	renderLine := func(text string) string {
		if width > 4 {
			return bodyStyle.Width(width).Render(text)
		}
		return body(text)
	}

	lines := []string{
		subtitle(entry.Title),
	}
	if entry.Topic != "" || entry.Category != "" {
		meta := entry.Topic
		if entry.Category != "" && entry.Category != entry.Topic {
			if meta != "" {
				meta += " (" + entry.Category + ")"
			} else {
				meta = entry.Category
			}
		}
		lines = append(lines, renderLine("Tema / Categoría: "+meta))
	}
	if entry.Kind != "" {
		lines = append(lines, renderLine("Tipo: "+entry.Kind))
	}
	if entry.SourceURL != "" {
		lines = append(lines, renderLine("Fuente: "+entry.SourceURL))
	}
	lines = append(lines, renderLine("Actualizado: "+formatProjectActivity(entry.UpdatedAt)))
	if entry.Content != "" {
		lines = append(lines, "", subtitle("◈ Contenido:"), renderLine(entry.Content))
	}
	return join(lines...)
}
