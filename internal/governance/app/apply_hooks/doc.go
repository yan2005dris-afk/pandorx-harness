// Package apply_hooks installs deterministic lifecycle hooks for Git and
// compatible coding agents (Antigravity, Codex) so that operational
// constraints are enforced before a push or commit lands.
//
// Hooks installed:
//
//   - .git/hooks/pre-push: branch guard, sync check, local CI gate
//   - .git/hooks/commit-msg: Risk: line validation
//   - .agents/hooks.json: Antigravity PreToolUse/PostToolUse hooks
//   - .codex/hooks.json: Codex PreToolUse/PostToolUse hooks
package apply_hooks
