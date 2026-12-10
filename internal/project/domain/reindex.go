package domain

// ReindexResult is the outcome of an explicit reindexing of the knowledge
// base. It exists so that a total failure is never indistinguishable from a
// success that indexed nothing: the caller always learns how many documents
// were considered, how many carry a vector now, and how many were skipped.
type ReindexResult struct {
	// Indexed counts the documents whose embedding vector was written.
	Indexed int `json:"indexed"`

	// Skipped counts the documents that were not embedded: they already
	// carried a vector, or the embedder refused them.
	Skipped int `json:"skipped"`

	// Total counts every document the reindex considered.
	Total int `json:"total"`

	// Errors carries one line per document the embedder refused. The first
	// of them is also the error the reindex returns.
	Errors []string `json:"errors,omitempty"`
}
