package provider

import "context"

// DelegatedRoleEnv identifies a Pandorx CLI provider running a delegated role.
const DelegatedRoleEnv = "PANDORX_DELEGATED_ROLE"

type delegatedRoleKey struct{}

// WithDelegatedRole returns a context that carries the role assigned by the
// harness to this invocation.
func WithDelegatedRole(ctx context.Context, role string) context.Context {
	return context.WithValue(ctx, delegatedRoleKey{}, role)
}

// DelegatedRoleFrom returns the role assigned by the harness to this invocation.
func DelegatedRoleFrom(ctx context.Context) string {
	role, _ := ctx.Value(delegatedRoleKey{}).(string)
	return role
}
