package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

var _ manage_capabilities.Repository = (*CapabilityRepositorySQLite)(nil)

const (
	kindSkill        = "skill"
	kindMCPServer    = "mcp_server"
	kindAgentProfile = "agent_profile"
)

// CapabilityRepositorySQLite satisfies manage_capabilities.Repository over SQLite.
type CapabilityRepositorySQLite struct {
	db *platsqlite.DB
}

// NewCapabilityRepositorySQLite creates a new CapabilityRepositorySQLite.
func NewCapabilityRepositorySQLite(db *platsqlite.DB) *CapabilityRepositorySQLite {
	return &CapabilityRepositorySQLite{db: db}
}

// DB returns the underlying SQLite DB.
func (r *CapabilityRepositorySQLite) DB() *platsqlite.DB {
	return r.db
}

func (r *CapabilityRepositorySQLite) registerCapability(ctx context.Context, kind, id string, value any, validate func() error) error {
	if err := validate(); err != nil {
		return fmt.Errorf("storage: validate %s %q: %w", kind, id, err)
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("storage: marshal %s %q: %w", kind, id, err)
	}

	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		var existing string
		err := tx.QueryRowContext(ctx, "SELECT id FROM capabilities WHERE kind = ? AND id = ?;", kind, id).Scan(&existing)
		if err == nil {
			displayName := kind
			if kind == kindMCPServer {
				displayName = "MCP server"
			} else if kind == kindAgentProfile {
				displayName = "agent profile"
			}
			return fmt.Errorf("%s %q already exists", displayName, id)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		query := `INSERT INTO capabilities (kind, id, payload, updated_at) VALUES (?, ?, ?, ?);`
		_, err = tx.ExecContext(ctx, query, kind, id, string(payload), time.Now().UTC())
		return err
	})
}

func (r *CapabilityRepositorySQLite) updateCapability(ctx context.Context, kind, id string, value any, validate func() error) error {
	if err := validate(); err != nil {
		return fmt.Errorf("storage: validate %s %q: %w", kind, id, err)
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("storage: marshal %s %q: %w", kind, id, err)
	}

	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		var existing string
		err := tx.QueryRowContext(ctx, "SELECT id FROM capabilities WHERE kind = ? AND id = ?;", kind, id).Scan(&existing)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				displayName := kind
				if kind == kindMCPServer {
					displayName = "MCP server"
				} else if kind == kindAgentProfile {
					displayName = "agent profile"
				}
				return fmt.Errorf("%s %q not found", displayName, id)
			}
			return err
		}

		query := `UPDATE capabilities SET payload = ?, updated_at = ? WHERE kind = ? AND id = ?;`
		_, err = tx.ExecContext(ctx, query, string(payload), time.Now().UTC(), kind, id)
		return err
	})
}

func (r *CapabilityRepositorySQLite) loadCapability(ctx context.Context, kind, id string, out any, validate func() error) error {
	if id == "" {
		displayName := kind
		if kind == kindMCPServer {
			displayName = "MCP server"
		} else if kind == kindAgentProfile {
			displayName = "agent profile"
		}
		return fmt.Errorf("storage: %s ID is required", displayName)
	}

	var raw string
	err := r.db.QueryRowContext(ctx, "SELECT payload FROM capabilities WHERE kind = ? AND id = ?;", kind, id).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			displayName := kind
			if kind == kindMCPServer {
				displayName = "MCP server"
			} else if kind == kindAgentProfile {
				displayName = "agent profile"
			}
			return fmt.Errorf("%s %q not found", displayName, id)
		}
		return err
	}

	displayName := kind
	if kind == kindMCPServer {
		displayName = "MCP server"
	} else if kind == kindAgentProfile {
		displayName = "agent profile"
	}

	if err := json.Unmarshal([]byte(raw), out); err != nil {
		return fmt.Errorf("storage: unmarshal %s %q: %w", displayName, id, err)
	}
	if err := validate(); err != nil {
		return fmt.Errorf("storage: validate %s %q: %w", displayName, id, err)
	}
	return nil
}

func (r *CapabilityRepositorySQLite) listCapabilities(ctx context.Context, kind string, newValue func() any, validate func(any) error) ([]any, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT payload FROM capabilities WHERE kind = ?;", kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var values []any
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		val := newValue()
		if err := json.Unmarshal([]byte(raw), val); err != nil {
			return nil, fmt.Errorf("storage: unmarshal %s: %w", kind, err)
		}
		if err := validate(val); err != nil {
			return nil, fmt.Errorf("storage: validate %s: %w", kind, err)
		}
		values = append(values, val)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func (r *CapabilityRepositorySQLite) checkProfileReferences(tx *sql.Tx, ctx context.Context, p governance.AgentProfile) error {
	for _, id := range p.SkillIDs {
		var found string
		err := tx.QueryRowContext(ctx, "SELECT id FROM capabilities WHERE kind = ? AND id = ?;", kindSkill, id).Scan(&found)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("agent profile %q: skill %q not found", p.ID, id)
			}
			return err
		}
	}
	for _, id := range p.MCPServerIDs {
		var found string
		err := tx.QueryRowContext(ctx, "SELECT id FROM capabilities WHERE kind = ? AND id = ?;", kindMCPServer, id).Scan(&found)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("agent profile %q: MCP server %q not found", p.ID, id)
			}
			return err
		}
	}
	return nil
}

func (r *CapabilityRepositorySQLite) deleteCapability(ctx context.Context, kind, id string, refs func(governance.AgentProfile) []string) error {
	displayName := kind
	if kind == kindMCPServer {
		displayName = "MCP server"
	} else if kind == kindAgentProfile {
		displayName = "agent profile"
	}
	if id == "" {
		return fmt.Errorf("storage: %s ID is required", displayName)
	}

	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		var existing string
		err := tx.QueryRowContext(ctx, "SELECT id FROM capabilities WHERE kind = ? AND id = ?;", kind, id).Scan(&existing)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%s %q not found", displayName, id)
			}
			return err
		}

		if refs != nil {
			rows, err := tx.QueryContext(ctx, "SELECT payload FROM capabilities WHERE kind = ?;", kindAgentProfile)
			if err != nil {
				return err
			}
			defer rows.Close()

			for rows.Next() {
				var raw string
				if err := rows.Scan(&raw); err != nil {
					return err
				}
				var p governance.AgentProfile
				if err := json.Unmarshal([]byte(raw), &p); err != nil {
					return err
				}
				for _, ref := range refs(p) {
					if ref == id {
						if kind == kindMCPServer {
							return fmt.Errorf("%w: %q by agent profile %q", governance.ErrMCPServerReferenced, id, p.ID)
						}
						return fmt.Errorf("%s %q is referenced by agent profile %q", displayName, id, p.ID)
					}
				}
			}
			if err := rows.Err(); err != nil {
				return err
			}
		}

		_, err = tx.ExecContext(ctx, "DELETE FROM capabilities WHERE kind = ? AND id = ?;", kind, id)
		return err
	})
}

func (r *CapabilityRepositorySQLite) RegisterSkill(ctx context.Context, v governance.Skill) error {
	return r.registerCapability(ctx, kindSkill, v.ID, v, v.Validate)
}

func (r *CapabilityRepositorySQLite) RegisterMCPServer(ctx context.Context, v governance.MCPServer) error {
	return r.registerCapability(ctx, kindMCPServer, v.ID, v, v.Validate)
}

func (r *CapabilityRepositorySQLite) RegisterAgentProfile(ctx context.Context, v governance.AgentProfile) error {
	if err := v.Validate(); err != nil {
		return fmt.Errorf("storage: validate agent profile %q: %w", v.ID, err)
	}
	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		if err := r.checkProfileReferences(tx, ctx, v); err != nil {
			return err
		}
		var existing string
		err := tx.QueryRowContext(ctx, "SELECT id FROM capabilities WHERE kind = ? AND id = ?;", kindAgentProfile, v.ID).Scan(&existing)
		if err == nil {
			return fmt.Errorf("agent profile %q already exists", v.ID)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		payload, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("storage: marshal agent profile %q: %w", v.ID, err)
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO capabilities (kind, id, payload, updated_at) VALUES (?, ?, ?, ?);",
			kindAgentProfile, v.ID, string(payload), time.Now().UTC())
		return err
	})
}

func (r *CapabilityRepositorySQLite) UpdateSkill(ctx context.Context, v governance.Skill) error {
	return r.updateCapability(ctx, kindSkill, v.ID, v, v.Validate)
}

func (r *CapabilityRepositorySQLite) UpdateMCPServer(ctx context.Context, v governance.MCPServer) error {
	return r.updateCapability(ctx, kindMCPServer, v.ID, v, v.Validate)
}

func (r *CapabilityRepositorySQLite) UpdateAgentProfile(ctx context.Context, v governance.AgentProfile) error {
	if err := v.Validate(); err != nil {
		return fmt.Errorf("storage: validate agent profile %q: %w", v.ID, err)
	}
	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		var existing string
		err := tx.QueryRowContext(ctx, "SELECT id FROM capabilities WHERE kind = ? AND id = ?;", kindAgentProfile, v.ID).Scan(&existing)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("agent profile %q not found", v.ID)
			}
			return err
		}
		if err := r.checkProfileReferences(tx, ctx, v); err != nil {
			return err
		}
		payload, err := json.Marshal(v)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE capabilities SET payload = ?, updated_at = ? WHERE kind = ? AND id = ?;",
			string(payload), time.Now().UTC(), kindAgentProfile, v.ID)
		return err
	})
}

func (r *CapabilityRepositorySQLite) DeleteSkill(ctx context.Context, id string) error {
	return r.deleteCapability(ctx, kindSkill, id, func(p governance.AgentProfile) []string { return p.SkillIDs })
}

func (r *CapabilityRepositorySQLite) DeleteMCPServer(ctx context.Context, id string) error {
	return r.deleteCapability(ctx, kindMCPServer, id, func(p governance.AgentProfile) []string { return p.MCPServerIDs })
}

func (r *CapabilityRepositorySQLite) DeleteAgentProfile(ctx context.Context, id string) error {
	return r.deleteCapability(ctx, kindAgentProfile, id, nil)
}

func (r *CapabilityRepositorySQLite) GetSkill(ctx context.Context, id string) (governance.Skill, error) {
	var value governance.Skill
	return value, r.loadCapability(ctx, kindSkill, id, &value, func() error { return value.Validate() })
}

func (r *CapabilityRepositorySQLite) GetMCPServer(ctx context.Context, id string) (governance.MCPServer, error) {
	var value governance.MCPServer
	return value, r.loadCapability(ctx, kindMCPServer, id, &value, func() error { return value.Validate() })
}

func (r *CapabilityRepositorySQLite) GetAgentProfile(ctx context.Context, id string) (governance.AgentProfile, error) {
	var value governance.AgentProfile
	return value, r.loadCapability(ctx, kindAgentProfile, id, &value, func() error { return value.Validate() })
}

func (r *CapabilityRepositorySQLite) ListSkills(ctx context.Context) ([]governance.Skill, error) {
	values, err := r.listCapabilities(ctx, kindSkill, func() any { return &governance.Skill{} }, func(v any) error { return v.(*governance.Skill).Validate() })
	if err != nil {
		return nil, err
	}
	out := make([]governance.Skill, 0, len(values))
	for _, v := range values {
		out = append(out, *v.(*governance.Skill))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (r *CapabilityRepositorySQLite) ListMCPServers(ctx context.Context) ([]governance.MCPServer, error) {
	values, err := r.listCapabilities(ctx, kindMCPServer, func() any { return &governance.MCPServer{} }, func(v any) error { return v.(*governance.MCPServer).Validate() })
	if err != nil {
		return nil, err
	}
	out := make([]governance.MCPServer, 0, len(values))
	for _, v := range values {
		out = append(out, *v.(*governance.MCPServer))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (r *CapabilityRepositorySQLite) ListAgentProfiles(ctx context.Context) ([]governance.AgentProfile, error) {
	values, err := r.listCapabilities(ctx, kindAgentProfile, func() any { return &governance.AgentProfile{} }, func(v any) error { return v.(*governance.AgentProfile).Validate() })
	if err != nil {
		return nil, err
	}
	out := make([]governance.AgentProfile, 0, len(values))
	for _, v := range values {
		out = append(out, *v.(*governance.AgentProfile))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// ReplaceSkillVersion updates a skill only if its stored version still matches the reviewed version.
func (r *CapabilityRepositorySQLite) ReplaceSkillVersion(ctx context.Context, skill governance.Skill, version string) error {
	if err := skill.Validate(); err != nil {
		return err
	}
	payload, err := json.Marshal(skill)
	if err != nil {
		return err
	}
	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
			UPDATE capabilities SET payload = ?, updated_at = ?
			WHERE kind = ? AND id = ? AND json_extract(payload, '$.version') = ?`,
			string(payload), time.Now().UTC(), kindSkill, skill.ID, version)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("skill %q changed since version %s was read", skill.ID, version)
		}
		return nil
	})
}
