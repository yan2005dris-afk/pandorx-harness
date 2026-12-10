package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
)

func TestKnowledgeHubQuickSeed(t *testing.T) {
	origSeed := seedKnowledgeFunc
	origList := listKnowledgeFunc
	t.Cleanup(func() {
		seedKnowledgeFunc = origSeed
		listKnowledgeFunc = origList
	})

	t.Run("press s triggers seeding, reloads list, and shows status", func(t *testing.T) {
		seedKnowledgeFunc = func(_ context.Context) (knowledge.SeedResult, error) {
			return knowledge.SeedResult{
				Seeded:  []string{"go", "python"},
				Skipped: []string{"docker"},
			}, nil
		}
		listKnowledgeFunc = func() ([]KnowledgeEntry, error) {
			return []KnowledgeEntry{
				{ID: "doc:/docs/go", Title: "go (/docs/go)", Kind: "doc", Topic: "go"},
			}, nil
		}

		m := Model{Screen: ScreenKnowledgeHub}
		if view := m.viewKnowledgeHub(); !strings.Contains(view, "[s] sembrar") {
			t.Fatalf("expected footer hint to contain '[s] sembrar', got:\n%s", view)
		}

		// Press 's' to start seeding.
		next, cmd := m.updateKnowledge(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
		m = next.(Model)
		if !m.Knowledge.Seeding {
			t.Fatalf("expected Seeding=true after pressing 's'")
		}
		if cmd == nil {
			t.Fatalf("expected non-nil seed command")
		}
		if view := m.viewKnowledgeHub(); !strings.Contains(view, "Sembrando conocimiento desde Context7") {
			t.Fatalf("expected seeding indicator in view, got:\n%s", view)
		}

		// Execute seed command and feed resulting message.
		seedMsg := cmd()
		next, reloadCmd := m.updateKnowledge(seedMsg)
		m = next.(Model)
		if m.Knowledge.Seeding {
			t.Fatalf("expected Seeding=false after knowledgeSeededMsg")
		}
		if !strings.Contains(m.Knowledge.Status, "Seed completado: 2 sembrados, 1 omitidos") {
			t.Fatalf("unexpected status: %q", m.Knowledge.Status)
		}
		if reloadCmd == nil {
			t.Fatalf("expected reload command after successful seed")
		}

		// Execute reload command and feed knowledgeLoadedMsg.
		loadMsg := reloadCmd()
		next, _ = m.updateKnowledge(loadMsg)
		m = next.(Model)
		if len(m.Knowledge.Items) != 1 || m.Knowledge.Items[0].Title != "go (/docs/go)" {
			t.Fatalf("unexpected reloaded items: %+v", m.Knowledge.Items)
		}
	})

	t.Run("seed error sets error status without crashing", func(t *testing.T) {
		seedKnowledgeFunc = func(_ context.Context) (knowledge.SeedResult, error) {
			return knowledge.SeedResult{}, errors.New("network offline")
		}

		m := Model{Screen: ScreenKnowledgeHub}
		next, cmd := m.updateKnowledge(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
		m = next.(Model)
		next, reloadCmd := m.updateKnowledge(cmd())
		m = next.(Model)

		if m.Knowledge.Seeding {
			t.Fatalf("expected Seeding=false after error")
		}
		if !m.Knowledge.StatusIsErr || !strings.Contains(m.Knowledge.Status, "network offline") {
			t.Fatalf("expected error status, got status=%q isErr=%v", m.Knowledge.Status, m.Knowledge.StatusIsErr)
		}
		if reloadCmd != nil {
			t.Fatalf("expected nil reloadCmd on seed error")
		}
	})
}
