package lineage

// NativeFallbackRequest is the host's report before invoking a native implementer.
type NativeFallbackRequest struct {
	Unit       string   `json:"unit"`
	Session    string   `json:"session"`
	Runtime    string   `json:"runtime"`
	Capability string   `json:"capability"`
	Cause      string   `json:"cause"`
	Depth      int      `json:"depth"`
	Authorized bool     `json:"authorized"`
	Task       string   `json:"task"`
	Acceptance []string `json:"acceptance"`
	References []string `json:"references,omitempty"`
}

const (
	NativeCauseUnavailable = "delegate_provider_unavailable"
	// NativeCauseSaturated: the external workers had no free slot (native overflow).
	NativeCauseSaturated = "delegate_capacity_saturated"
	NativeReserved       = "reserved"
	NativeIndeterminate  = "indeterminate"
	NativeFailed         = "failed"
	NativeAwaitingReview = "awaiting_review_approval"
)

// NativeFallbackRecord identifies an attempt without claiming a Pandorx lineage
// for work run by the host.
type NativeFallbackRecord struct {
	ID       string   `json:"id"`
	Unit     string   `json:"unit"`
	Session  string   `json:"-"`
	Runtime  string   `json:"runtime"`
	Cause    string   `json:"cause"`
	State    string   `json:"state"`
	AgentID  string   `json:"agent_id,omitempty"`
	Evidence []string `json:"evidence,omitempty"`
}
