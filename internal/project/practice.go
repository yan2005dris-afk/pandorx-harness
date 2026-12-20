package project

// SchemaPractice is the JSON schema id for a practice item.
const SchemaPractice = "pandorx.practice/v1"

// PracticeItem is a best-practice guideline stored in knowledge_items with kind='practice'.
type PracticeItem struct {
	Schema    string `json:"schema"`
	ID        string `json:"id"`      // "practice:<profile>:<guideline_name>"
	Profile   string `json:"profile"` // profile name (e.g. "backend-go")
	Name      string `json:"name"`    // guideline name
	Title     string `json:"title"`
	Content   string `json:"content"`    // Markdown content
	SourceURL string `json:"source_url"` // origin file or URL
	Hash      string `json:"hash"`       // SHA-256 hex of Content
	State     string `json:"state"`      // "verified" (from embedded profile) or "unverified" (agent-learned)
}
