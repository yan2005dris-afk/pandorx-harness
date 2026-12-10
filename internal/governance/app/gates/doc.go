// Package gates provides deterministic binary gates that verify code
// artifacts before and after any task or flow execution.
//
// Gates operate purely on Go standard library parsers (go/ast, go/parser,
// go/token) and unified diff parsing — no external dependencies, no CGO.
//
// Available gates:
//   - AST Complexity Gate: cyclomatic complexity per function, forbidden imports.
//   - Diff Boundary Gate: file protection rules, scope bloat detection.
//
// The GovernanceEngine orchestrates sequential or parallel execution of
// configured gates and aggregates their reports into a single deterministic
// verdict.
package gates
