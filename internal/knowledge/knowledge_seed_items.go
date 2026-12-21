package knowledge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/project"
)

// BuiltinSeedItem describes a curated, language-scoped knowledge item seeded
// idempotently into knowledge_items during initial database setup.
//
// Convention for future languages (TypeScript, Python, etc.):
//   - Add a subtopic with ID "subtopic-<lang>-project-structure" and slug "project-structure"
//     under the corresponding topic in builtinSeedTopics.
//   - Append curated items to builtinSeedItems with ID "practice:<lang>:<slug>",
//     TopicID "topic-<lang>", SubtopicID "subtopic-<lang>-project-structure",
//     and a verifiable SourceURL.
type BuiltinSeedItem struct {
	ID         string
	TopicID    string
	SubtopicID string
	Profile    string
	Name       string
	Title      string
	Content    string
	SourceURL  string
}

var builtinSeedItems = []BuiltinSeedItem{
	{
		ID:         "practice:go:project-structure-packages",
		TopicID:    "topic-go",
		SubtopicID: "subtopic-go-project-structure",
		Profile:    "go-project-structure",
		Name:       "project-structure-packages",
		Title:      "Go project structure: cohesive feature packages over global layers",
		SourceURL:  "https://go.dev/doc/modules/layout",
		Content: `# Go Project Structure: Cohesive Feature Packages

## Core principles
- Organize packages under internal/ by business capability or feature (e.g. internal/orders, internal/billing, internal/memory), not by horizontal technical layers (internal/controllers, internal/services, internal/repositories).
- Prefer flat packages with multiple files (order.go, service.go, store.go) over nested micro-packages with 1 file each.
- Keep package names short, singular, and descriptive; avoid generic buckets like util, common, shared, or helpers.
- Create a subpackage only when there is a real dependency boundary (heavy external SDK, CGO/platform boundary, or multiple implementations of a shared contract).

## Why it matters
- Reduces package-name collisions and aliased imports across callers.
- Keeps changes localized to a single feature package instead of touching 4-5 layers per change.
- Prevents circular imports caused by splitting tightly coupled types across artificial layer directories.

## References
- Official Go module layout guide: https://go.dev/doc/modules/layout
- Layers vs Features in Go (Golandia): https://www.youtube.com/watch?v=z9MPfx8fWk0&t=233s
- Example repository: https://github.com/culturadevops/golandia-codigo/tree/main/pruebas-estructura-api-real`,
	},
	{
		ID:         "practice:go:project-structure-hexagonal",
		TopicID:    "topic-go",
		SubtopicID: "subtopic-go-project-structure",
		Profile:    "go-project-structure",
		Name:       "project-structure-hexagonal",
		Title:      "Go hexagonal architecture: selective Ports & Adapters",
		SourceURL:  "https://github.com/culturadevops/golandia-codigo/tree/main/pruebas-hexagonal",
		Content: `# Selective Hexagonal Architecture (Ports & Adapters) in Go

## When to introduce an interface (Port)
- Define an interface only when there are 2+ real implementations (e.g. multiple LLM/provider adapters, multiple storage backends, or transport adapters) or slow/non-deterministic external I/O (network APIs, external CLIs).
- Define interfaces on the consumer side (the package that uses the dependency), keeping them small (1-3 methods), rather than creating global ports/ and adapters/ trees upfront.

## When NOT to introduce an interface
- Avoid single-implementation interfaces for local filesystem operations or SQLite repositories: real tests using t.TempDir() and in-memory SQLite (:memory:) are fast, deterministic, and catch real SQL/IO bugs without mock drift.
- Do not split every feature into domain/, app/, ports/, adapters/ subdirectories unless the domain genuinely requires strict isolation and multiple exchangeable adapters.

## References
- Flat vs Hexagonal in Go (Golandia): https://www.youtube.com/watch?v=X5CMsHjTAmw
- Example repository: https://github.com/culturadevops/golandia-codigo/tree/main/pruebas-hexagonal
- Official Go module layout guide: https://go.dev/doc/modules/layout`,
	},
	{
		ID:         "practice:go:project-structure-archetypes",
		TopicID:    "topic-go",
		SubtopicID: "subtopic-go-project-structure",
		Profile:    "go-project-structure",
		Name:       "project-structure-archetypes",
		Title:      "Go project structure archetypes: API, CLI (cmd/), and Desktop / multi-surface",
		SourceURL:  "https://go.dev/doc/modules/layout",
		Content: `# Go Project Structure Archetypes

## 1. HTTP / gRPC API backend
- cmd/api/main.go: thin composition root (config loading, dependency wiring, graceful shutdown).
- internal/platform/ (or focused leaf packages like internal/sqlite, internal/config): cross-cutting infrastructure.
- internal/<feature>/: cohesive vertical feature packages (handler.go, service.go, store.go, types.go).

## 2. CLI tool (cmd/)
- cmd/<bin>/main.go: thin entrypoint (<50 lines) that builds the app and delegates to internal/cli.
- internal/cli/: flag parsing, subcommands, and output formatting (text/JSON).
- internal/<capability>/: reusable domain/service packages with zero dependency on CLI flags or terminal I/O.

## 3. Desktop or multi-surface app (Wails / TUI + CLI)
- Core business packages in internal/ stay UI-agnostic (never import internal/cli, internal/tui, or desktop bindings).
- Thin presentation surfaces (cmd/<bin>, internal/tui, studio/ for Wails/web UI) consume the core through stable service APIs or IPC contracts (pkg/ipc when shared across module boundaries).
- Enforce import direction with a lightweight Go architecture guard test (go/parser over internal/).

## References
- Official Go module layout guide: https://go.dev/doc/modules/layout`,
	},
}

// BuiltinSeedItems returns the curated list of default knowledge items seeded
// alongside builtinSeedTopics.
func BuiltinSeedItems() []BuiltinSeedItem {
	out := make([]BuiltinSeedItem, len(builtinSeedItems))
	copy(out, builtinSeedItems)
	return out
}

func (item BuiltinSeedItem) marshalPracticePayload() (string, error) {
	sum := sha256.Sum256([]byte(item.Content))
	practice := project.PracticeItem{
		Schema:    "pandorx.practice.v1",
		ID:        item.ID,
		Profile:   item.Profile,
		Name:      item.Name,
		Title:     item.Title,
		Content:   item.Content,
		SourceURL: item.SourceURL,
		Hash:      hex.EncodeToString(sum[:]),
		State:     "verified",
	}
	raw, err := json.Marshal(practice)
	if err != nil {
		return "", fmt.Errorf("marshal builtin seed item %q: %w", item.ID, err)
	}
	return string(raw), nil
}
