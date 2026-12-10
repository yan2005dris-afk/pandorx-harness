package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

func TestListKnowledge(t *testing.T) {
	t.Run("returns empty when database does not exist", func(t *testing.T) {
		t.Setenv("PANDORX_HOME", t.TempDir())
		entries, err := ListKnowledge()
		if err != nil {
			t.Fatalf("ListKnowledge() error = %v", err)
		}
		if len(entries) != 0 {
			t.Errorf("ListKnowledge() returned %d entries, want 0", len(entries))
		}
	})

	t.Run("fails soft on corrupt database", func(t *testing.T) {
		t.Setenv("PANDORX_HOME", t.TempDir())
		dbPath := storage.KnowledgeDBPath()
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dbPath, []byte("not a sqlite database"), 0o600); err != nil {
			t.Fatal(err)
		}
		entries, err := ListKnowledge()
		if err != nil {
			t.Fatalf("ListKnowledge() error = %v", err)
		}
		if len(entries) != 0 {
			t.Errorf("ListKnowledge() returned %d entries, want 0", len(entries))
		}
	})

	t.Run("reads seeded tech_doc and gotcha entries", func(t *testing.T) {
		t.Setenv("PANDORX_HOME", t.TempDir())
		db := openKnowledgeTestDB(t, storage.KnowledgeDBPath())
		defer db.Close()

		now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
		older := now.Add(-2 * time.Hour)

		if _, err := db.Exec(`INSERT INTO knowledge_topics (id, name, slug, category, description, created_at) VALUES (?, ?, ?, ?, '', ?)`,
			"topic-go", "Go", "go", "language", older); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO knowledge_topics (id, name, slug, category, description, created_at) VALUES (?, ?, ?, ?, '', ?)`,
			"topic-community", "Community", "community", "community", older); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"doc:go-context", "topic-go", "tech_doc", "Go context cancellation",
			"https://pkg.go.dev/context",
			`{"content":"Always call cancel() to release resources."}`,
			10, now, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"gotcha:sqlite-wal", "topic-community", "gotcha", "SQLite WAL busy timeout",
			"https://sqlite.org/wal.html",
			`{"problem":"SQLITE_BUSY under concurrent writes","solution":"Enable WAL and busy_timeout."}`,
			5, older, older); err != nil {
			t.Fatal(err)
		}

		entries, err := ListKnowledge()
		if err != nil {
			t.Fatalf("ListKnowledge() error = %v", err)
		}
		if len(entries) != 2 {
			t.Fatalf("ListKnowledge() returned %d entries, want 2: %#v", len(entries), entries)
		}

		if entries[0].Title != "Go context cancellation" || entries[0].Topic != "Go" || entries[0].Category != "language" {
			t.Errorf("first entry = %#v", entries[0])
		}
		if entries[0].SourceURL != "https://pkg.go.dev/context" || !strings.Contains(entries[0].Content, "Always call cancel()") {
			t.Errorf("first entry content/source = %#v", entries[0])
		}
		if entries[1].Title != "SQLite WAL busy timeout" || !strings.Contains(entries[1].Content, "SQLITE_BUSY") || !strings.Contains(entries[1].Content, "Enable WAL") {
			t.Errorf("second entry = %#v", entries[1])
		}
	})
}

func TestKnowledgeHubMenuEntryStartsLoad(t *testing.T) {
	t.Setenv("PANDORX_HOME", t.TempDir())
	m := New(&pDetector{})
	m.Menu.Picker.Cursor = menuKnowledge
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.Screen != ScreenKnowledgeHub || !m.Knowledge.Loading {
		t.Fatalf("menu entry state = (%v, %#v), want knowledge hub loading", m.Screen, m.Knowledge)
	}
	if cmd == nil {
		t.Fatal("opening the knowledge hub did not schedule a load command")
	}
	msg := cmd()
	if _, ok := msg.(knowledgeLoadedMsg); !ok {
		t.Errorf("load command returned %T, want knowledgeLoadedMsg", msg)
	}
}

func TestKnowledgeHubEmptyStateAndNavigation(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenKnowledgeHub
	view := m.View()
	for _, want := range []string{"Conocimiento global", "No hay entradas", "pandorx knowledge remember", "pandorx sync-docs"} {
		if !strings.Contains(view, want) {
			t.Errorf("empty knowledge view is missing %q:\n%s", want, view)
		}
	}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Screen != ScreenMenu {
		t.Errorf("escape from empty knowledge view returned to screen %q, want ScreenMenu", m.Screen)
	}
}

func TestKnowledgeHubListDetailAndTransitions(t *testing.T) {
	t.Setenv("PANDORX_HOME", t.TempDir())
	db := openKnowledgeTestDB(t, storage.KnowledgeDBPath())
	now := time.Date(2026, 12, 7, 12, 30, 0, 0, time.UTC)
	if _, err := db.Exec(`INSERT INTO knowledge_topics (id, name, slug, category, description, created_at) VALUES (?, ?, ?, ?, '', ?)`,
		"topic-bubbletea", "Bubble Tea", "bubbletea", "tui", now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"doc:bt-cmds", "topic-bubbletea", "tech_doc", "Bubble Tea Commands",
		"https://github.com/charmbracelet/bubbletea",
		`{"content":"Run I/O inside tea.Cmd functions, never directly in Update."}`,
		8, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"doc:bt-keys", "topic-bubbletea", "tech_doc", "Bubble Tea KeyMsg",
		"https://github.com/charmbracelet/bubbletea#keys",
		`{"content":"Match tea.KeyMsg via msg.String()."}`,
		4, now.Add(-time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	m := New(&pDetector{})
	m.Menu.Picker.Cursor = menuKnowledge
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	updated, _ = m.Update(cmd())
	m = updated.(Model)

	if len(m.Knowledge.Items) != 2 {
		t.Fatalf("loaded %d knowledge entries, want 2", len(m.Knowledge.Items))
	}

	listView := m.View()
	for _, want := range []string{"Conocimiento global", "Bubble Tea Commands", "Bubble Tea KeyMsg"} {
		if !strings.Contains(listView, want) {
			t.Errorf("list view is missing %q:\n%s", want, listView)
		}
	}

	// Move down with j and open detail with Enter
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = updated.(Model)
	if m.Knowledge.Picker.Cursor != 1 {
		t.Fatalf("j moved cursor to %d, want 1", m.Knowledge.Picker.Cursor)
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if !m.Knowledge.Detail {
		t.Fatal("enter did not open detail view")
	}

	detailView := m.View()
	for _, want := range []string{"Bubble Tea KeyMsg", "Bubble Tea (tui)", "https://github.com/charmbracelet/bubbletea#keys", "Match tea.KeyMsg"} {
		if !strings.Contains(detailView, want) {
			t.Errorf("detail view is missing %q:\n%s", want, detailView)
		}
	}

	// Up/down in detail mode must not change cursor
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = updated.(Model)
	if m.Knowledge.Picker.Cursor != 1 {
		t.Errorf("up in detail mode changed cursor to %d, want 1", m.Knowledge.Picker.Cursor)
	}

	// Enter toggles detail off back to list
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.Knowledge.Detail {
		t.Fatal("enter in detail mode did not return to list")
	}

	// Open detail again, then Esc returns to list, second Esc returns to menu
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Knowledge.Detail || m.Screen != ScreenKnowledgeHub {
		t.Fatalf("first esc state = (detail=%v, screen=%v), want (false, ScreenKnowledgeHub)", m.Knowledge.Detail, m.Screen)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Screen != ScreenMenu {
		t.Errorf("second esc returned to screen %v, want ScreenMenu", m.Screen)
	}
}

func TestKnowledgeHubWrapsLongDetailsToTerminalWidth(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenKnowledgeHub
	m.Knowledge = KnowledgeHub{
		Items: []KnowledgeEntry{{
			ID:        "doc:long",
			Title:     strings.Repeat("long-knowledge-title-", 4),
			Topic:     "Go",
			Category:  "language",
			SourceURL: "https://example.com/" + strings.Repeat("segment/", 10),
			Content:   strings.Repeat("very long documentation content word ", 8),
			UpdatedAt: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),
		}},
		Picker: Picker{Options: []string{strings.Repeat("long-knowledge-title-", 4)}},
	}
	for _, detail := range []bool{false, true} {
		m.Knowledge.Detail = detail
		for i, line := range strings.Split(m.View(), "\n") {
			if width := lipgloss.Width(line); width > 80 {
				t.Errorf("detail=%v line %d is %d columns wide, want at most 80: %q", detail, i, width, line)
			}
		}
	}
}

func openKnowledgeTestDB(t *testing.T, path string) *platsqlite.DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := platsqlite.Open(path, platsqlite.ScopeKnowledge)
	if err != nil {
		t.Fatal(err)
	}
	return db
}
