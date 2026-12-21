// Package telemetry is the observability context: it aggregates the token and
// cost usage recorded in step records, exports lineages as OTLP traces and
// stores the agent spans with their pruning policy.
//
// It is a leaf: it reads the SQLite step records and span tables and depends
// on no other business package.
package telemetry
