package domain

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// SchedulingConfig is the `scheduling` section of the shared configuration.
// It lives in the machine or workspace configuration file, never in a
// per-process flag, so every worker of a workspace database applies the same
// durable limits.
//
// Zero values mean "not configured in this layer": a limit of 0 is unlimited,
// an empty duration or mode is filled by the defaults, and maps merge key by
// key. A layer cannot reset a scalar to zero once a lower layer set it.
type SchedulingConfig struct {
	GlobalLimit       int                 `json:"global_limit,omitempty"`
	ProviderLimits    map[string]int      `json:"provider_limits,omitempty"`
	ModelLimits       map[string]int      `json:"model_limits,omitempty"`
	PriorityAgingWait string              `json:"priority_aging_wait,omitempty"`
	RetryAfterCap     string              `json:"retry_after_cap,omitempty"`
	RetryAfterJitter  string              `json:"retry_after_jitter,omitempty"`
	FallbackMode      string              `json:"fallback_mode,omitempty"`
	FallbackChains    map[string][]string `json:"fallback_chains,omitempty"`
}

// Fallback modes. Off is the default and keeps strict selection.
const (
	SchedulingFallbackOff      = "off"
	SchedulingFallbackExplicit = "explicit"
)

// DefaultSchedulingConfig returns the values that reproduce today's behavior:
// unlimited concurrency and no fallback, plus the approved defaults of the
// features the later units consume.
func DefaultSchedulingConfig() SchedulingConfig {
	return SchedulingConfig{
		PriorityAgingWait: "15m",
		RetryAfterCap:     "15m",
		RetryAfterJitter:  "30s",
		FallbackMode:      SchedulingFallbackOff,
	}
}

// IsZero reports whether the section was not configured at all.
func (s SchedulingConfig) IsZero() bool {
	return s.GlobalLimit == 0 && len(s.ProviderLimits) == 0 && len(s.ModelLimits) == 0 &&
		len(s.FallbackChains) == 0 && s.PriorityAgingWait == "" && s.RetryAfterCap == "" &&
		s.RetryAfterJitter == "" && s.FallbackMode == ""
}

// Durations parses the configured durations. Empty values stay zero and are
// filled by the defaults at resolution time.
func (s SchedulingConfig) Durations() (aging, retryAfterCap, retryAfterJitter time.Duration, err error) {
	if aging, err = parseSchedulingDuration("priority_aging_wait", s.PriorityAgingWait); err != nil {
		return 0, 0, 0, err
	}
	if retryAfterCap, err = parseSchedulingDuration("retry_after_cap", s.RetryAfterCap); err != nil {
		return 0, 0, 0, err
	}
	if retryAfterJitter, err = parseSchedulingDuration("retry_after_jitter", s.RetryAfterJitter); err != nil {
		return 0, 0, 0, err
	}
	return aging, retryAfterCap, retryAfterJitter, nil
}

func parseSchedulingDuration(field, value string) (time.Duration, error) {
	if value == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("scheduling %s: %w", field, err)
	}
	if d < 0 {
		return 0, fmt.Errorf("scheduling %s: %q is negative", field, value)
	}
	return d, nil
}

// Validate rejects limits and values the scheduler cannot honor. It runs on
// the resolved section, so a higher layer may override an invalid lower one.
func (s SchedulingConfig) Validate() error {
	if s.GlobalLimit < 0 {
		return fmt.Errorf("scheduling global_limit %d is negative", s.GlobalLimit)
	}
	for field, limits := range map[string]map[string]int{"provider_limits": s.ProviderLimits, "model_limits": s.ModelLimits} {
		for scope, limit := range limits {
			if scope == "" {
				return fmt.Errorf("scheduling %s has an empty scope", field)
			}
			if limit < 0 {
				return fmt.Errorf("scheduling %s[%q] %d is negative", field, scope, limit)
			}
		}
	}
	if _, _, _, err := s.Durations(); err != nil {
		return err
	}
	switch s.FallbackMode {
	case "", SchedulingFallbackOff, SchedulingFallbackExplicit:
	default:
		return fmt.Errorf("scheduling fallback_mode %q is not one of %q, %q", s.FallbackMode, SchedulingFallbackOff, SchedulingFallbackExplicit)
	}
	for key, chain := range s.FallbackChains {
		if strings.TrimSpace(key) == "" || len(chain) == 0 {
			return fmt.Errorf("scheduling fallback_chains[%q] is empty", key)
		}
		seen := make(map[string]struct{}, len(chain))
		for _, entry := range chain {
			provider, _, err := ParseFallbackTarget(entry)
			if err != nil {
				return fmt.Errorf("scheduling fallback_chains[%q]: %w", key, err)
			}
			if _, duplicate := seen[provider]; duplicate {
				return fmt.Errorf("scheduling fallback_chains[%q] repeats %q", key, provider)
			}
			seen[provider] = struct{}{}
			desc, ok := Provider(provider)
			if !ok || !desc.HasFlowAdapter {
				return fmt.Errorf("scheduling fallback_chains[%q]: provider %q has no run_flow adapter", key, provider)
			}
		}
	}
	return nil
}

func ParseFallbackTarget(entry string) (provider, model string, err error) {
	provider, model, hasModel := strings.Cut(strings.TrimSpace(entry), "/")
	provider, model = strings.TrimSpace(provider), strings.TrimSpace(model)
	if provider == "" || (hasModel && model == "") {
		return "", "", fmt.Errorf("fallback entry %q must be provider or provider/model", entry)
	}
	return provider, model, nil
}

// MergeSchedulingConfig layers override over base. Scalars replace a base
// value when the override sets them; maps merge per key so a workspace can
// tune one provider without discarding the machine's other entries.
func MergeSchedulingConfig(base, override SchedulingConfig) SchedulingConfig {
	out := base
	if override.GlobalLimit != 0 {
		out.GlobalLimit = override.GlobalLimit
	}
	if override.PriorityAgingWait != "" {
		out.PriorityAgingWait = override.PriorityAgingWait
	}
	if override.RetryAfterCap != "" {
		out.RetryAfterCap = override.RetryAfterCap
	}
	if override.RetryAfterJitter != "" {
		out.RetryAfterJitter = override.RetryAfterJitter
	}
	if override.FallbackMode != "" {
		out.FallbackMode = override.FallbackMode
	}
	out.ProviderLimits = mergeMap(base.ProviderLimits, override.ProviderLimits)
	out.ModelLimits = mergeMap(base.ModelLimits, override.ModelLimits)
	out.FallbackChains = mergeMap(base.FallbackChains, override.FallbackChains)
	return out
}

func mergeMap[K comparable, V any](base, override map[K]V) map[K]V {
	if len(base) == 0 && len(override) == 0 {
		return nil
	}
	out := make(map[K]V, len(base)+len(override))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range override {
		out[key] = value
	}
	return out
}

// JSON returns the canonical section payload: encoding/json sorts map keys,
// so equal sections serialize identically.
func (s SchedulingConfig) JSON() string {
	data, err := json.Marshal(s)
	if err != nil {
		return "{}"
	}
	return string(data)
}

// Fingerprint returns a stable hash of the section for the worker log,
// independent of map order.
func (s SchedulingConfig) Fingerprint() string {
	sum := sha256.Sum256([]byte(s.JSON()))
	return fmt.Sprintf("sha256:%x", sum[:])
}

// Configuration layers reported with the resolved section.
const (
	SchedulingSourceDefault   = "default"
	SchedulingSourceMachine   = "machine"
	SchedulingSourceWorkspace = "workspace"
)

// ResolveSchedulingConfig applies the layers in increasing precedence -
// defaults, machine, workspace - and validates the result. The source names
// the highest layer that set a value, for the worker log.
func ResolveSchedulingConfig(machine, workspace *SchedulingConfig) (SchedulingConfig, string, error) {
	effective := DefaultSchedulingConfig()
	source := SchedulingSourceDefault
	if machine != nil && !machine.IsZero() {
		effective = MergeSchedulingConfig(effective, *machine)
		source = SchedulingSourceMachine
	}
	if workspace != nil && !workspace.IsZero() {
		effective = MergeSchedulingConfig(effective, *workspace)
		source = SchedulingSourceWorkspace
	}
	if err := effective.Validate(); err != nil {
		return SchedulingConfig{}, "", err
	}
	return effective, source, nil
}
