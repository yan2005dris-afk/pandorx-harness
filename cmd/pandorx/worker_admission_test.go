package main

import (
	"context"
	"errors"
	orchdelegate "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	"testing"
	"time"
)

const mib = int64(1 << 20)

func TestResolveWorkerConcurrency(t *testing.T) {
	tests := []struct {
		name, flag, env string
		want            int
		wantErr         bool
	}{
		{name: "auto defaults to five", flag: "auto", want: 5},
		{name: "empty means auto", flag: "", want: 5},
		{name: "auto honors env max", flag: "auto", env: "8", want: 8},
		{name: "fixed number wins", flag: "2", env: "8", want: 2},
		{name: "zero clamps to one", flag: "0", want: 1},
		{name: "invalid env falls back", flag: "auto", env: "x", want: 5},
		{name: "garbage flag errors", flag: "many", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PANDORX_WORKER_CONCURRENCY", tt.env)
			got, err := orchdelegate.ResolveWorkerConcurrency(orchdelegate.WorkerConcurrencyRequest{Flag: tt.flag})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %t", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Fatalf("got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestMinFreeMemBytes(t *testing.T) {
	tests := []struct {
		name string
		env  string
		want int64
	}{
		{name: "unset uses 2048 MiB default", env: "", want: 2048 * mib},
		{name: "nonnegative override is MiB", env: "512", want: 512 * mib},
		{name: "zero disables memory reserve", env: "0", want: 0},
		{name: "negative override uses default", env: "-1", want: 2048 * mib},
		{name: "invalid override uses default", env: "invalid", want: 2048 * mib},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PANDORX_WORKER_MIN_FREE_MB", tt.env)
			if got := minFreeMemBytes(); got != tt.want {
				t.Fatalf("minFreeMemBytes() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestAdmissionGate(t *testing.T) {
	t.Run("admits when memory is above the reserve", func(t *testing.T) {
		g := newAdmissionGate(2048*mib, func() (int64, error) { return 4096 * mib, nil })
		g.running = 3
		if !g.admit() {
			t.Fatal("want admit with enough free memory")
		}
	})
	t.Run("zero reserve disables the memory check", func(t *testing.T) {
		g := newAdmissionGate(0, func() (int64, error) { return 1 * mib, nil })
		g.running = 1
		if !g.admit() {
			t.Fatal("want admit when the memory reserve is disabled")
		}
	})
	t.Run("holds a new job when memory is below the reserve", func(t *testing.T) {
		g := newAdmissionGate(2048*mib, func() (int64, error) { return 512 * mib, nil })
		g.running = 1
		if g.admit() {
			t.Fatal("want hold while another job runs and memory is low")
		}
	})
	t.Run("always admits when nothing is running", func(t *testing.T) {
		g := newAdmissionGate(2048*mib, func() (int64, error) { return 1 * mib, nil })
		if !g.admit() {
			t.Fatal("want admit with zero running jobs")
		}
	})
	t.Run("admits when memory is unknown", func(t *testing.T) {
		g := newAdmissionGate(2048*mib, func() (int64, error) { return 0, errors.New("no /proc") })
		g.running = 4
		if !g.admit() {
			t.Fatal("want admit when memory cannot be read")
		}
	})
	t.Run("acquire waits until memory frees up", func(t *testing.T) {
		free := 512 * mib
		g := newAdmissionGate(2048*mib, func() (int64, error) { return free, nil })
		g.pollEvery = 5 * time.Millisecond
		g.running = 1
		done := make(chan error, 1)
		go func() { done <- g.acquire(context.Background()) }()
		select {
		case <-done:
			t.Fatal("acquire returned while memory was low")
		case <-time.After(30 * time.Millisecond):
		}
		g.release() // the running job finishes: zero running admits
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("acquire did not resume after release")
		}
		if g.running != 1 {
			t.Fatalf("running = %d, want 1", g.running)
		}
	})
	t.Run("acquire stops on context cancel", func(t *testing.T) {
		g := newAdmissionGate(2048*mib, func() (int64, error) { return 1 * mib, nil })
		g.running = 1
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := g.acquire(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want canceled", err)
		}
	})
}

func TestParseMemAvailable(t *testing.T) {
	got, err := parseMemAvailable("MemTotal:       14000000 kB\nMemFree:          100 kB\nMemAvailable:    2097152 kB\n")
	if err != nil || got != 2048*mib {
		t.Fatalf("got %d, %v; want %d", got, err, 2048*mib)
	}
	if _, err := parseMemAvailable("MemTotal: 1 kB\n"); err == nil {
		t.Fatal("want error without MemAvailable")
	}
}
