package sqlite

import (
	"testing"

	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// BenchmarkKnowledgeSearchFree measures the full search on the audit fixture.
func BenchmarkKnowledgeSearchFree(b *testing.B) {
	db, err := platsqlite.Open(":memory:", platsqlite.ScopeKnowledge)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
 INSERT INTO knowledge_topics(id,name,slug,category,created_at) VALUES ('audit','Audit','audit','sqlite',CURRENT_TIMESTAMP);
 WITH RECURSIVE seq(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM seq WHERE i<3000)
 INSERT INTO knowledge_items(id,topic_id,kind,title,source_url,payload,created_at,updated_at)
 SELECT printf('practice:%04d', i),'audit','practice',
 CASE WHEN i%10=0 THEN 'sqlite cache checkpoint' ELSE 'database guide' END,
 'https://example.com/audit',
 json_object('Title','Guide','Content',CASE WHEN i%10=0 THEN 'sqlite cache checkpoint tuning guide with extended background' ELSE 'database replication overview' END),
 CURRENT_TIMESTAMP,CURRENT_TIMESTAMP FROM seq;
 INSERT INTO knowledge_items(id,topic_id,kind,title,source_url,payload,created_at,updated_at)
 VALUES
 ('practice:old','audit','practice','vacuum recovery journal','https://example.com/old','{"Title":"vacuum recovery journal","Content":"vacuum recovery journal vacuum recovery journal"}',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
 ('practice:new','audit','practice','vacuum recommended','https://example.com/new','{"Title":"vacuum recommended","Content":"sqlite WAL and busy timeout"}',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
 INSERT INTO knowledge_relations(source_kind,source_id,relation_type,target_scope,target_kind,target_id,provenance,created_at)
 VALUES ('knowledge_item','practice:new','supersedes','knowledge','knowledge_item','practice:old','user',CURRENT_TIMESTAMP);
 `)
	if err != nil {
		b.Fatal(err)
	}
	store := NewKnowledgeStoreSQLite(db, nil)
	for _, query := range []string{"sqlite cache checkpoint", "database replication overview", "vacuum recovery journal"} {
		b.Run(query, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if _, err := store.SearchFree(b.Context(), query, 5); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
