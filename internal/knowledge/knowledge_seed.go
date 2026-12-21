package knowledge

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// SeedData contains the predefined topics and their subtopics.
var builtinSeedTopics = []TopicWithSubtopics{
	{
		Topic: Topic{
			ID:          "topic-go",
			Name:        "Go",
			Slug:        "go",
			Category:    "language",
			Description: "The Go programming language, concurrency patterns, and tooling.",
		},
		Subtopics: []Subtopic{
			{
				ID:      "subtopic-go-concurrency",
				Name:    "Concurrency",
				Slug:    "concurrency",
				Summary: "Goroutines, channels, sync primitives, errgroup, and leak prevention.",
			},
			{
				ID:      "subtopic-go-context",
				Name:    "Context",
				Slug:    "context",
				Summary: "Context cancellation, deadlines, timeouts, and request-scoped values.",
			},
			{
				ID:      "subtopic-go-generics",
				Name:    "Generics",
				Slug:    "generics",
				Summary: "Type parameters, constraints, and generic data structures.",
			},
			{
				ID:      "subtopic-go-testing",
				Name:    "Testing",
				Slug:    "testing",
				Summary: "Table-driven tests, subtests, fake implementations, and benchmarks.",
			},
			{
				ID:      "subtopic-go-project-structure",
				Name:    "Project Structure",
				Slug:    "project-structure",
				Summary: "Idiomatic Go package layout, selective hexagonal architecture, and API/CLI/desktop archetypes.",
			},
		},
	},
	{
		Topic: Topic{
			ID:          "topic-typescript",
			Name:        "TypeScript",
			Slug:        "typescript",
			Category:    "language",
			Description: "TypeScript type system, strict mode configurations, and language idioms.",
		},
		Subtopics: []Subtopic{
			{
				ID:      "subtopic-ts-generics",
				Name:    "Generics",
				Slug:    "generics",
				Summary: "Generic types, interfaces, constraints, and mapped types.",
			},
			{
				ID:      "subtopic-ts-type-narrowing",
				Name:    "Type Narrowing",
				Slug:    "type-narrowing",
				Summary: "Discriminated unions, type guards, and exhaustive checking.",
			},
			{
				ID:      "subtopic-ts-decorators",
				Name:    "Decorators",
				Slug:    "decorators",
				Summary: "Stage 3 ECMAScript and TypeScript decorator patterns and metadata.",
			},
			{
				ID:      "subtopic-ts-events",
				Name:    "Eventos",
				Slug:    "eventos",
				Summary: "Typed event emitters, listener management, and asynchronous event streams.",
			},
		},
	},
	{
		Topic: Topic{
			ID:          "topic-python",
			Name:        "Python",
			Slug:        "python",
			Category:    "language",
			Description: "Python modern language features, async ecosystems, and package management.",
		},
		Subtopics: []Subtopic{
			{
				ID:      "subtopic-py-asyncio",
				Name:    "Asyncio",
				Slug:    "asyncio",
				Summary: "Asynchronous I/O, event loops, tasks, coroutines, and task groups.",
			},
			{
				ID:      "subtopic-py-typing",
				Name:    "Type Hints",
				Slug:    "type-hints",
				Summary: "Typing module, protocols, runtime type checking, and MyPy/Pyright validation.",
			},
			{
				ID:      "subtopic-py-generators",
				Name:    "Generators and Iterators",
				Slug:    "generators-iterators",
				Summary: "Generator functions, yield from, iterator protocol, and memory efficiency.",
			},
		},
	},
	{
		Topic: Topic{
			ID:          "topic-docker",
			Name:        "Docker",
			Slug:        "docker",
			Category:    "infrastructure",
			Description: "Containerization, minimal image building, Docker Compose, and caching.",
		},
		Subtopics: []Subtopic{
			{
				ID:      "subtopic-docker-multistage",
				Name:    "Multi-stage Builds",
				Slug:    "multistage-builds",
				Summary: "Splitting build and runtime stages to create small and secure images.",
			},
			{
				ID:      "subtopic-docker-caching",
				Name:    "Layer Caching",
				Slug:    "layer-caching",
				Summary: "Optimizing Dockerfile directives for maximum layer cache reuse.",
			},
		},
	},
	{
		Topic: Topic{
			ID:          "topic-git",
			Name:        "Git",
			Slug:        "git",
			Category:    "vcs",
			Description: "Version control workflows, commit discipline, and branch management.",
		},
		Subtopics: []Subtopic{
			{
				ID:      "subtopic-git-rebase",
				Name:    "Interactive Rebase",
				Slug:    "interactive-rebase",
				Summary: "History rewriting, commit squashing, fixup commits, and conflict resolution.",
			},
			{
				ID:      "subtopic-git-worktrees",
				Name:    "Worktrees",
				Slug:    "worktrees",
				Summary: "Managing multiple working trees attached to the same repository.",
			},
		},
	},
}

// BuiltinSeedTopics returns the curated list of default topics and subtopics.
func BuiltinSeedTopics() []TopicWithSubtopics {
	return builtinSeedTopics
}

// SeedBuiltinKnowledge executes an idempotent seed into the knowledge database.
// It inserts topics, subtopics, and curated knowledge items using INSERT OR IGNORE
// and transactional consistency.
func SeedBuiltinKnowledge(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return fmt.Errorf("seed builtin knowledge: db is nil")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("seed builtin knowledge: begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	now := time.Now().UTC()

	const insertTopicSQL = `
INSERT OR IGNORE INTO knowledge_topics (id, name, slug, category, description, created_at)
VALUES (?, ?, ?, ?, ?, ?);
`
	topicStmt, err := tx.PrepareContext(ctx, insertTopicSQL)
	if err != nil {
		return fmt.Errorf("prepare topic stmt: %w", err)
	}
	defer topicStmt.Close()

	const insertSubtopicSQL = `
INSERT OR IGNORE INTO knowledge_subtopics (id, topic_id, name, slug, summary, created_at)
VALUES (?, ?, ?, ?, ?, ?);
`
	subtopicStmt, err := tx.PrepareContext(ctx, insertSubtopicSQL)
	if err != nil {
		return fmt.Errorf("prepare subtopic stmt: %w", err)
	}
	defer subtopicStmt.Close()

	for _, item := range builtinSeedTopics {
		if _, err := topicStmt.ExecContext(ctx,
			item.Topic.ID,
			item.Topic.Name,
			item.Topic.Slug,
			item.Topic.Category,
			item.Topic.Description,
			now,
		); err != nil {
			return fmt.Errorf("insert topic %q: %w", item.Topic.Slug, err)
		}

		for _, sub := range item.Subtopics {
			if _, err := subtopicStmt.ExecContext(ctx,
				sub.ID,
				item.Topic.ID,
				sub.Name,
				sub.Slug,
				sub.Summary,
				now,
			); err != nil {
				return fmt.Errorf("insert subtopic %q for topic %q: %w", sub.Slug, item.Topic.Slug, err)
			}
		}
	}

	const insertItemSQL = `
INSERT OR IGNORE INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at)
VALUES (?, ?, 'practice', ?, ?, ?, 100, ?, ?);
`
	itemStmt, err := tx.PrepareContext(ctx, insertItemSQL)
	if err != nil {
		return fmt.Errorf("prepare knowledge item stmt: %w", err)
	}
	defer itemStmt.Close()

	for _, item := range builtinSeedItems {
		payload, err := item.marshalPracticePayload()
		if err != nil {
			return err
		}
		if _, err := itemStmt.ExecContext(ctx,
			item.ID,
			item.TopicID,
			item.Title,
			item.SourceURL,
			payload,
			now,
			now,
		); err != nil {
			return fmt.Errorf("insert knowledge item %q: %w", item.ID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit seed: %w", err)
	}

	return nil
}
