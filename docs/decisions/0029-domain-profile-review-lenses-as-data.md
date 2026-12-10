# ADR 0029: Domain Profile Review Lenses as Data

- **Status:** Proposed
- **Date:** 2026-11-21
- **Amends:** ADR 0024 (Pandorx Native Review Lenses)
- **Tracks:** PDD task `domain-profiles-best-practices` PR 4, `profile-frontend-and-lenses`

## Context

ADR 0024 established five **native** Pandorx review lenses (`specs-contract`, `reuse-cohesion`, `complexity-clarity`, `security-resilience`, `adversarial-invariants`) as the canonical set. These lenses are hardcoded constants in `internal/orchestration/lens.go` and validated by `ParseLens()` and `Profile.Validate()`.

The domain-profile system (ADR 0028) introduced `Profile` as a declarative bundle that can declare which lenses a reviewer step should run via `roles.reviewer.lenses`. However, the validation layer rejected any lens name not in the native set — meaning a `frontend` profile could not declare domain-specific lenses like `a11y`, `responsive`, or `performance` without modifying the Go source.

This created a gap: profiles are meant to be data-driven configurations, yet the lens set was a compile-time constant.

## Decision

Extend the lens system so that **domain-specific lenses** declared by a profile are valid review lenses, without promoting them to native status. The lens set now has two tiers:

### 1. Native Lenses (unchanged)

The five ADR 0024 lenses remain canonical and universal. They are valid in every flow, regardless of profile. `NativeLenses()` and `Lens.Native()` are unchanged.

### 2. Domain Lenses (new)

Domain lenses are additional review perspectives that apply to specific project types. They are:

- Defined as typed constants alongside native lenses.
- Included in `SupportedLenses()` so `ParseLens()` and `Lens.Valid()` accept them.
- Distinguished from native lenses via `Lens.Native()` returning `false`.
- Expected to carry a `Mandate()` description so the reviewer prompt knows what to check.

The initial domain lenses are:

| Lens | Domain | Mandate |
|---|---|---|
| `a11y` | Frontend | Checks accessibility compliance (WCAG criteria, semantic HTML, ARIA attributes, keyboard navigation). |
| `responsive` | Frontend | Checks responsive design (breakpoints, fluid layouts, mobile-first patterns, viewport handling). |
| `performance` | Frontend | Checks frontend performance (bundle size, lazy loading, render optimization, asset strategies). |

### Implementation Details

- `lens.go`: New constants `LensA11y`, `LensResponsive`, `LensPerformance`. New function `DomainLenses()` returns the domain lens set. `SupportedLenses()` returns the union of native + domain lenses. `Lens.Mandate()` covers domain lenses.
- `profile.go`: `Profile.Validate()` already validates lenses against `Lens.Valid()`, which now includes domain lenses — no structural change needed.
- `frontend/profile.yaml`: Declares `specs-contract`, `a11y`, `responsive`, `performance` as reviewer lenses.

## Consequences

- **Positive:** Profiles can declare domain-specific review lenses as data (YAML), not code. Adding a new domain lens requires one constant + one mandate string, then declaring it in a profile.
- **Positive:** The five native lenses remain universal — a Go backend project with no profile override still gets all five.
- **Neutral:** `SupportedLenses()` grows beyond `NativeLenses()`. Tests that assert equality between the two must be updated.
- **Risk:** A domain lens without a proper mandate produces an empty prompt instruction. Mitigated by requiring `Mandate()` coverage in tests.

## Alternatives Considered

1. **Free-form lens strings in profiles:** Allow any string in `roles.reviewer.lenses` and skip validation. Rejected — typos would be silent until review time.
2. **Profile-scoped lens registry:** Each profile carries its own lens definitions (name + mandate). Rejected — lenses are shared concepts across profiles; `a11y` means the same thing for React and Vue.
3. **Keep lenses native-only:** Profiles could only subset the five native lenses. Rejected — frontend projects need review dimensions the native set does not cover.
