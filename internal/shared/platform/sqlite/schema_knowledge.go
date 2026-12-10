package sqlite

// knowledgeSchemaDDL contains the DDL for the Global Knowledge SQLite database.
// Tables: knowledge_topics, knowledge_subtopics, knowledge_items, knowledge_relations.
// Legacy tables (knowledge_tech_docs, knowledge_community_gotchas) are excluded per ADR 0023
// and migrated into knowledge_items on open when present.
var knowledgeSchemaDDL = `
CREATE TABLE IF NOT EXISTS knowledge_topics (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    slug TEXT NOT NULL UNIQUE,
    category TEXT NOT NULL,
    description TEXT,
    created_at TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_knowledge_topics_slug ON knowledge_topics(slug);
CREATE INDEX IF NOT EXISTS idx_knowledge_topics_category ON knowledge_topics(category);

CREATE TABLE IF NOT EXISTS knowledge_subtopics (
    id TEXT PRIMARY KEY,
    topic_id TEXT NOT NULL,
    name TEXT NOT NULL,
    slug TEXT NOT NULL,
    summary TEXT,
    created_at TIMESTAMP NOT NULL,
    FOREIGN KEY(topic_id) REFERENCES knowledge_topics(id) ON DELETE CASCADE,
    UNIQUE(topic_id, slug)
);

CREATE INDEX IF NOT EXISTS idx_knowledge_subtopics_topic_id ON knowledge_subtopics(topic_id);
CREATE INDEX IF NOT EXISTS idx_knowledge_subtopics_slug ON knowledge_subtopics(slug);

CREATE TABLE IF NOT EXISTS knowledge_items (
    id TEXT PRIMARY KEY,
    topic_id TEXT NOT NULL REFERENCES knowledge_topics(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    title TEXT NOT NULL,
    source_url TEXT NOT NULL,
    payload TEXT NOT NULL,
    score INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_knowledge_items_topic_id ON knowledge_items(topic_id);
CREATE INDEX IF NOT EXISTS idx_knowledge_items_kind ON knowledge_items(kind);
CREATE INDEX IF NOT EXISTS idx_knowledge_items_source_url ON knowledge_items(source_url);

CREATE VIRTUAL TABLE IF NOT EXISTS knowledge_items_fts USING fts5(
    id UNINDEXED,
    title,
    content
);

CREATE TRIGGER IF NOT EXISTS trg_knowledge_items_ai AFTER INSERT ON knowledge_items BEGIN
    DELETE FROM knowledge_items_fts WHERE id = NEW.id;
    INSERT INTO knowledge_items_fts(id, title, content)
    VALUES (
        NEW.id,
        NEW.title,
        CASE WHEN json_valid(NEW.payload) THEN coalesce(
            json_extract(NEW.payload, '$.content'),
            trim(coalesce(json_extract(NEW.payload, '$.problem'), '') || ' ' || coalesce(json_extract(NEW.payload, '$.solution'), '')),
            ''
        ) ELSE '' END
    );
END;

CREATE TRIGGER IF NOT EXISTS trg_knowledge_items_au AFTER UPDATE ON knowledge_items BEGIN
    DELETE FROM knowledge_items_fts WHERE id = OLD.id;
    INSERT INTO knowledge_items_fts(id, title, content)
    VALUES (
        NEW.id,
        NEW.title,
        CASE WHEN json_valid(NEW.payload) THEN coalesce(
            json_extract(NEW.payload, '$.content'),
            trim(coalesce(json_extract(NEW.payload, '$.problem'), '') || ' ' || coalesce(json_extract(NEW.payload, '$.solution'), '')),
            ''
        ) ELSE '' END
    );
END;

CREATE TRIGGER IF NOT EXISTS trg_knowledge_items_ad AFTER DELETE ON knowledge_items BEGIN
    DELETE FROM knowledge_items_fts WHERE id = OLD.id;
END;

CREATE TABLE IF NOT EXISTS knowledge_relations (
    source_kind TEXT NOT NULL CHECK (source_kind = 'knowledge_item'),
    source_id TEXT NOT NULL,
    relation_type TEXT NOT NULL,
    target_scope TEXT NOT NULL CHECK (target_scope IN ('knowledge', 'external')),
    target_kind TEXT NOT NULL,
    target_id TEXT NOT NULL,
    provenance TEXT NOT NULL CHECK (provenance IN ('user', 'agent')),
    evidence TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    CHECK ((target_scope = 'knowledge' AND target_kind = 'knowledge_item') OR
           (target_scope = 'external' AND target_kind IN ('github_issue', 'github_pull_request'))),
    PRIMARY KEY (source_kind, source_id, relation_type, target_scope, target_kind, target_id)
);

CREATE INDEX IF NOT EXISTS idx_knowledge_relations_source ON knowledge_relations(source_kind, source_id);
CREATE INDEX IF NOT EXISTS idx_knowledge_relations_target ON knowledge_relations(target_scope, target_kind, target_id);
`
