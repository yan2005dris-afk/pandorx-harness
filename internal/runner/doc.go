// Package runner orchestrates Pandorx flows end to end: it plans and runs
// multi-role flows, applies skills, evaluates review gates, verifies changes,
// seals receipts, records lineage and telemetry, and hosts the delegation
// server with its filesystem, git, process, Docker, SQLite, model-catalog and
// documentation adapters.
//
// The lineage value objects live in [lineage] and the skill publication in
// [skills]: both are consumed by other contexts (provider, jobs, memory,
// chat, config hooks, PDD), so they stay separate from the runner core to
// keep the import graph acyclic.
package runner
