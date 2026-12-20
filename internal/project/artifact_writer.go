package project

// ArtifactWriter is the port that persists the KDD artifacts to the
// workspace file system (pdd/context/).
//
// The implementation lives in an adapter so the business logic of
// compiling decisions into Markdown never touches the disk directly.
type ArtifactWriter interface {
	// WriteDecisionADR writes one ADR markdown file for a decision and
	// returns the path it wrote. The file name follows the ADR-000X
	// convention derived from the decision's stage number.
	WriteDecisionADR(dir string, id string, content string) (string, error)

	// WriteProjectContext compiles and writes the unified project-context.md
	// from all decisions. It replaces any previous content: the file is a
	// materialized view, never hand-edited.
	WriteProjectContext(dir string, content string) error
}
