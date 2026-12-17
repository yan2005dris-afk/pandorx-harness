package delegate_jobs

import (
	"context"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// Unit dispatch states reported by the child-batch inspection.
const (
	DelegationUnitDispatched = "dispatched"
	DelegationUnitMissing    = "missing"
)

// DelegationTreeAncestor is one Job above a target, nearest first.
type DelegationTreeAncestor struct {
	JobID string `json:"job_id"`
	Depth int    `json:"depth"`
}

// DelegationTreeNode is one Job of a reconstructed tree. BatchID is the parent
// batch that dispatched it (empty for the root) and Depth counts batch edges
// from the root.
type DelegationTreeNode struct {
	JobID   string `json:"job_id"`
	BatchID string `json:"batch_id,omitempty"`
	Depth   int    `json:"depth"`
	State   string `json:"state"`
	Role    string `json:"role"`
	Ticket  string `json:"ticket,omitempty"`
}

// DelegationTreeUnit is one unit of a batch: the sealed ledger entry when it
// exists, reconciled with the live Job state.
type DelegationTreeUnit struct {
	Ticket  string                 `json:"ticket"`
	Role    string                 `json:"role"`
	Mode    project.ChildBatchMode `json:"mode"`
	JobID   string                 `json:"job_id,omitempty"`
	AgentID string                 `json:"agent_id,omitempty"`
	State   string                 `json:"state,omitempty"`
}

// DelegationTreeBatch is one batch decided by a Job in the tree. Outcome is
// empty while the ledger is open; Mode defaults to pandorx for legacy rows.
type DelegationTreeBatch struct {
	BatchID     string                    `json:"batch_id"`
	ParentJobID string                    `json:"parent_job_id"`
	Decision    string                    `json:"decision"`
	Mode        project.ChildBatchMode    `json:"mode"`
	Sealed      bool                      `json:"sealed"`
	Outcome     project.ChildBatchOutcome `json:"outcome,omitempty"`
	Units       []DelegationTreeUnit      `json:"units"`
}

// DelegationTree is the reconstructed subtree of one root, root first.
// Truncated reports that a cycle was cut by the depth bound.
type DelegationTree struct {
	Nodes     []DelegationTreeNode  `json:"nodes"`
	Batches   []DelegationTreeBatch `json:"batches"`
	Truncated bool                  `json:"truncated"`
}

// DelegationTreeRepository reconstructs the delegation hierarchy from the
// child-batch decisions and the group membership of dispatched Jobs.
type DelegationTreeRepository interface {
	Ancestors(ctx context.Context, jobID string) ([]DelegationTreeAncestor, error)
	Descendants(ctx context.Context, jobID string) (DelegationTree, error)
	Depth(ctx context.Context, jobID string) (int, error)
}
