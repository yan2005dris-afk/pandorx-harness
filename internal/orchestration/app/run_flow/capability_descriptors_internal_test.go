package run_flow

import (
	"reflect"
	"testing"
)

// TestEveryCapabilitySetFieldHasExactlyOneRow pins the shape of the vocabulary:
// every typed field of the set is read by exactly one descriptor row, so a
// field without a row (or a row without a field) cannot pass unnoticed.
func TestEveryCapabilitySetFieldHasExactlyOneRow(t *testing.T) {
	typ := reflect.TypeOf(ProviderCapabilitySet{})
	if typ.NumField() != len(capabilityDescriptors) {
		t.Fatalf("ProviderCapabilitySet has %d fields and the table %d rows; every capability is one field and one row",
			typ.NumField(), len(capabilityDescriptors))
	}
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if field.Type.Kind() != reflect.Bool {
			t.Fatalf("field %s is %s; a capability field defaults to false", field.Name, field.Type)
		}
		set := ProviderCapabilitySet{}
		reflect.ValueOf(&set).Elem().Field(i).SetBool(true)
		matched := 0
		for _, descriptor := range capabilityDescriptors {
			if descriptor.declared(set) {
				matched++
			}
		}
		if matched != 1 {
			t.Errorf("field %s is read by %d rows, want exactly one", field.Name, matched)
		}
	}
}

// TestCapabilityVocabularyComesFromTheTable proves the table is the only list:
// unique names with a getter each, and the published vocabulary matches it.
func TestCapabilityVocabularyComesFromTheTable(t *testing.T) {
	seen := map[string]bool{}
	for _, descriptor := range capabilityDescriptors {
		if descriptor.name == "" {
			t.Fatal("a descriptor has no name")
		}
		if descriptor.declared == nil {
			t.Fatalf("descriptor %q has no getter", descriptor.name)
		}
		if seen[descriptor.name] {
			t.Fatalf("duplicate capability %q", descriptor.name)
		}
		seen[descriptor.name] = true
	}
	if got := KnownProviderCapabilities(); len(got) != len(capabilityDescriptors) {
		t.Fatalf("KnownProviderCapabilities() = %v, want one name per row", got)
	}
}

// TestAddingACapabilityRowExtendsTheVocabulary simulates the additive change of
// ADR 0044 D4: one new row is enough for normalization and lookup, and no
// consumer keeps a list of its own to update.
func TestAddingACapabilityRowExtendsTheVocabulary(t *testing.T) {
	original := capabilityDescriptors
	t.Cleanup(func() { capabilityDescriptors = original })
	capabilityDescriptors = append(append([]capabilityDescriptor{}, original...),
		capabilityDescriptor{name: "telepathy", declared: func(ProviderCapabilitySet) bool { return false }})

	if _, err := NormalizeRequiredCapabilities([]string{"telepathy"}); err != nil {
		t.Fatalf("a new row was rejected by normalization: %v", err)
	}
	if _, ok := capabilityDescriptorFor("telepathy"); !ok {
		t.Fatal("the new row is not part of the vocabulary")
	}
	if _, err := NormalizeRequiredCapabilities([]string{"levitation"}); err == nil {
		t.Fatal("a name without a row was accepted")
	}
}
