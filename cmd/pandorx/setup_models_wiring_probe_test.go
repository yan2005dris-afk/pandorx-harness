package main

import (
	"testing"
)

// TestTheSetupWiresTheSourceOfTheModels proves that the setup asks the
// providers which models they offer.
//
// Without the wiring, every consultation fails with "no source of models is
// available" and the screen degrades to the curated catalog of pandorx in
// silence: no test of the screen would notice, because the screen asks a
// port and the port is not there.
func TestTheSetupWiresTheSourceOfTheModels(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(ws)

	m, closeFn, err := newSetupModel()
	if err != nil {
		t.Fatalf("the model of the setup: %v", err)
	}
	defer closeFn()

	if m.ModelLister == nil {
		t.Fatal("the setup does not wire the source of the models")
	}
}
