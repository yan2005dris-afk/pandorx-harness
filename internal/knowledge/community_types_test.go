package knowledge

import (
	"testing"
)

// TestCommunityFindingValidate pins the evidence contract: query, community
// and source url are mandatory.
func TestCommunityFindingValidate(t *testing.T) {
	valid := CommunityFinding{
		Query:     "bbolt update conflict",
		Title:     "How to handle bbolt update conflicts",
		Problem:   "concurrent updates fail",
		Solution:  "use a single writer",
		SourceURL: "https://stackoverflow.com/questions/1",
		Community: "StackOverflow",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid finding: %v", err)
	}
	cases := []struct {
		name string
		f    CommunityFinding
	}{
		{"no query", CommunityFinding{Community: "Reddit", SourceURL: "https://x"}},
		{"no community", CommunityFinding{Query: "q", SourceURL: "https://x"}},
		{"no source url", CommunityFinding{Query: "q", Community: "Reddit"}},
	}
	for _, tc := range cases {
		if err := tc.f.Validate(); err == nil {
			t.Fatalf("%s: expected an error, got none", tc.name)
		}
	}
}

// TestNormalizeKnowledgeQuery pins the cache key: case and spacing do not
// create a second entry for the same question.
func TestNormalizeKnowledgeQuery(t *testing.T) {
	cases := []struct{ in, want string }{
		{"  Bbolt Update   Conflict ", "bbolt update conflict"},
		{"bbolt update conflict", "bbolt update conflict"},
		{"ERROR: nil pointer", "error: nil pointer"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizeKnowledgeQuery(tc.in); got != tc.want {
			t.Fatalf("NormalizeKnowledgeQuery(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
