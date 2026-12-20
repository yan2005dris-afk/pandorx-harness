package memory

import (
	"context"
	"fmt"
)

const (
	MaxRelatedRecords = 25
	defaultRelated    = 10
)

type Direction string

const (
	DirectionIncoming Direction = "incoming"
	DirectionOutgoing Direction = "outgoing"
	DirectionBoth     Direction = "both"
)

func (d Direction) Valid() bool {
	return d == DirectionIncoming || d == DirectionOutgoing || d == DirectionBoth
}

type RelationsRepository interface {
	ReplacePDDIndex(ctx context.Context, records []RecordSummary) error
	Resolve(ctx context.Context, ref Reference) (RecordSummary, bool, error)
	PutRelation(ctx context.Context, relation Relation) error
	FindRelations(ctx context.Context, ref Reference, direction Direction, limit int) ([]Relation, error)
}

type RelationsService struct {
	repository RelationsRepository
}

func NewRelationsService(repository RelationsRepository) *RelationsService {
	return &RelationsService{repository: repository}
}

type LinkedRecord struct {
	Relation Relation      `json:"relation"`
	Record   RecordSummary `json:"record"`
}

// SyncPDD refreshes the metadata index from the authoritative Markdown tree.
// Replacing index rows does not delete relations, so removed targets remain
// visible as missing until an explicit relation is repaired or removed.
func (s *RelationsService) SyncPDD(ctx context.Context, workspaceRoot string) error {
	if s == nil || s.repository == nil {
		return fmt.Errorf("relations: repository is required")
	}
	records, err := ScanPDD(workspaceRoot)
	if err != nil {
		return err
	}
	if err := ValidatePDDIndex(records); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.repository.ReplacePDDIndex(ctx, records); err != nil {
		return fmt.Errorf("relations: replace PDD metadata index: %w", err)
	}
	return nil
}

func (s *RelationsService) Create(ctx context.Context, relation Relation) (Relation, error) {
	if s == nil || s.repository == nil {
		return Relation{}, fmt.Errorf("relations: repository is required")
	}
	relation = relation.Normalize()
	if err := relation.Validate(); err != nil {
		return Relation{}, fmt.Errorf("relations: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return Relation{}, err
	}
	if _, found, err := s.repository.Resolve(ctx, relation.Source); err != nil {
		return Relation{}, fmt.Errorf("relations: resolve source: %w", err)
	} else if !found {
		return Relation{}, fmt.Errorf("relations: source %s does not exist", relation.Source.Key())
	}
	if relation.Target.Scope != ScopeExternal {
		if _, found, err := s.repository.Resolve(ctx, relation.Target); err != nil {
			return Relation{}, fmt.Errorf("relations: resolve target: %w", err)
		} else if !found {
			return Relation{}, fmt.Errorf("relations: target %s does not exist", relation.Target.Key())
		}
	}
	if err := s.repository.PutRelation(ctx, relation); err != nil {
		return Relation{}, fmt.Errorf("relations: persist relation: %w", err)
	}
	return relation, nil
}

func (s *RelationsService) Related(ctx context.Context, ref Reference, direction Direction, limit int) ([]LinkedRecord, error) {
	if s == nil || s.repository == nil {
		return nil, fmt.Errorf("relations: repository is required")
	}
	if err := ref.Validate(); err != nil {
		return nil, fmt.Errorf("relations: reference: %w", err)
	}
	if !direction.Valid() {
		return nil, fmt.Errorf("relations: direction must be incoming, outgoing, or both")
	}
	if limit <= 0 {
		limit = defaultRelated
	}
	if limit > MaxRelatedRecords {
		limit = MaxRelatedRecords
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	items, err := s.repository.FindRelations(ctx, ref, direction, limit)
	if err != nil {
		return nil, fmt.Errorf("relations: find linked records: %w", err)
	}
	linked := make([]LinkedRecord, 0, len(items))
	for _, relation := range items {
		other := relation.Source
		if relation.Source == ref {
			other = relation.Target
		}
		record, found, err := s.repository.Resolve(ctx, other)
		if err != nil {
			return nil, fmt.Errorf("relations: resolve linked record %s: %w", other.Key(), err)
		}
		if !found {
			record = RecordSummary{Reference: other, Title: other.ID, Status: "missing"}
			if other.Scope == ScopeExternal {
				record.Status = "unresolved"
			}
		}
		linked = append(linked, LinkedRecord{Relation: relation, Record: record})
	}
	return linked, nil
}
