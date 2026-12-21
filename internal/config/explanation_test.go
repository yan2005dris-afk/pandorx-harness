package config

import (
	"testing"
)

// TestTheExplanationScaleHasThreeLevels pins the scale of the explanation.
// The bottom of the scale is still an explanation - the reason of a decision
// - so the scale never reaches silence.
func TestTheExplanationScaleHasThreeLevels(t *testing.T) {
	for _, level := range []ExplanationLevel{
		ExplanationWhy,
		ExplanationContext,
		ExplanationDetailed,
	} {
		if !level.Valid() {
			t.Errorf("the level %q is not valid", level)
		}
	}
	for _, level := range []ExplanationLevel{"", "shout", "why "} {
		if level.Valid() {
			t.Errorf("the level %q is valid", level)
		}
	}
}

// TestTheDefaultExplanationLevelIsOnTheScale keeps the fallback honest: a
// role nobody configured still explains.
func TestTheDefaultExplanationLevelIsOnTheScale(t *testing.T) {
	if !DefaultExplanationLevel.Valid() {
		t.Errorf("the default level %q is not on the scale", DefaultExplanationLevel)
	}
}
