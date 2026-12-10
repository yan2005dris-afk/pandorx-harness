// Package domain defines the pure types for context window management and
// token budgeting.
//
// It addresses three concerns of the pandorx harness:
//
//  1. ContextWindow and Budget types track token usage per role and trigger
//     compaction when thresholds are exceeded.
//
//  2. The app/compaction package offers a deterministic Compactor that
//     distills conversation history into architectural decisions, completed
//     tasks (with lineage hashes), and active blockers — preserving provenance.
//
//  3. The app/prompt package provides a PromptBuilder that separates static
//     (cacheable) blocks from dynamic (ephemeral) blocks, emitting metadata
//     compatible with Claude and Gemini prompt caching.
//
// The package is structured as follows:
//
//   - ContextWindow, Budget, and TokenCounter are pure domain types.
//   - Compaction logic lives in app/compaction.
//   - Prompt assembly with cache breakpoints lives in app/prompt.
package domain
