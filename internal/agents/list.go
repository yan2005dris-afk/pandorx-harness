package agents

// ListService provides registry listing and query operations for supported external agents.
type ListService struct {
	descriptors []Descriptor
}

// NewListService creates a ListService given a slice of agent descriptors.
func NewListService(descriptors []Descriptor) *ListService {
	return &ListService{descriptors: descriptors}
}

// Descriptors returns a copy of the registered agent descriptors.
func (s *ListService) Descriptors() []Descriptor {
	out := make([]Descriptor, len(s.descriptors))
	copy(out, s.descriptors)
	return out
}
