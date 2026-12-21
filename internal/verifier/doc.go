// Package verifier is the verification context: it runs the verification
// steps of a profile, analyzes the changed code, enforces the diff, scope and
// token budgets, evaluates the behavioral evals and renders the verification
// report.
//
// It is a leaf: it reads the workspace and the lineage value objects and
// depends on no other business package.
package verifier
