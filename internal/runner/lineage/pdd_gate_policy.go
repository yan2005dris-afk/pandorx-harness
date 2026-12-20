package lineage

// PDDGatePolicy is the scope and diff-budget policy declared by a PDD plan.
// It is carried by a delegated lineage so a review checkpoint can resume with
// the policy that was in force when the work started.
type PDDGatePolicy struct {
	DeclaredFiles   []string `json:"declared_files,omitempty"`
	PlanningOnly    bool     `json:"planning_only,omitempty"`
	StackedStrategy bool     `json:"stacked_strategy"`
}
