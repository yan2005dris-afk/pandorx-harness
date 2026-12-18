package sqlite_test

import (
	"path/filepath"
	"strings"
	"testing"

	orchs "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/native_fallback"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestNativeFallbackListsAndReconcilesStaleReservation(t *testing.T) {
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "native-fallback.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := t.Context()
	store := orchs.NativeFallbackSQLite{DB: db.DB}
	service := native_fallback.Service{Store: store}
	if err := store.Reserve(ctx, orchestration.NativeFallbackRecord{
		ID: "reservation-1", Unit: "unit-1", Session: "host-session", Runtime: "codex",
		Cause: orchestration.NativeCauseUnavailable, State: orchestration.NativeReserved,
	}); err != nil {
		t.Fatal(err)
	}
	active, err := service.Active(ctx)
	if err != nil || len(active) != 1 || active[0].ID != "reservation-1" {
		t.Fatalf("active = %+v, %v", active, err)
	}
	for _, args := range [][4]string{
		{"", "indeterminate", "why", ""},
		{"reservation-1", "failed", "why", ""},
		{"reservation-1", "indeterminate", "", ""},
	} {
		if _, err := service.Reconcile(ctx, args[0], args[1], args[2], args[3]); err == nil {
			t.Fatalf("reconcile %v accepted", args)
		}
	}
	first, err := service.Reconcile(ctx, "reservation-1", "indeterminate", "host died before reporting", "fixture-admin")
	if err != nil || first.State != orchestration.NativeIndeterminate || len(first.Evidence) != 1 ||
		!strings.Contains(first.Evidence[0], "fixture-admin") || !strings.Contains(first.Evidence[0], "host died before reporting") {
		t.Fatalf("reconciled = %+v, %v", first, err)
	}
	if again, err := service.Reconcile(ctx, "reservation-1", "indeterminate", "host died before reporting", "fixture-admin"); err != nil || len(again.Evidence) != 1 {
		t.Fatalf("repeated reconcile = %+v, %v", again, err)
	}
}
