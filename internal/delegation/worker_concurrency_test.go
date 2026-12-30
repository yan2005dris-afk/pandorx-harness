package delegation

import "testing"

func TestResolveWorkerConcurrency(t *testing.T) {
	tests := []struct {
		name             string
		flag             string
		env              string
		queued           int
		scale            bool
		want             int
		wantError        bool
		wantErrorMessage string
	}{
		{name: "default ceiling", want: 5},
		{name: "auto honors environment", flag: "auto", env: "8", want: 8},
		{name: "explicit flag overrides environment", flag: "2", env: "8", want: 2},
		{name: "zero explicit flag clamps to one", flag: "0", want: 1},
		{name: "negative explicit flag clamps to one", flag: "-2", want: 1},
		{name: "invalid environment uses default", flag: "auto", env: "invalid", want: 5},
		{name: "nonpositive environment uses default", env: "0", want: 5},
		{name: "negative environment uses default", env: "-2", want: 5},
		{name: "invalid explicit flag errors with normalized value", flag: " MANY ", wantError: true, wantErrorMessage: `worker: --concurrency must be "auto" or a number, got "many"`},
		{name: "queue scale keeps one slot for empty queue", scale: true, queued: 0, want: 1},
		{name: "ephemeral queue worker uses one slot", scale: true, queued: 2, want: 1},
		{name: "ephemeral queue worker ignores higher environment ceiling", env: "7", scale: true, queued: 2, want: 1},
		{name: "ephemeral queue worker ignores lower environment ceiling", env: "2", scale: true, queued: 5, want: 1},
		{name: "ephemeral worker still uses one with invalid environment", env: "invalid", scale: true, queued: 9, want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PANDORX_WORKER_CONCURRENCY", tt.env)
			got, err := ResolveWorkerConcurrency(WorkerConcurrencyRequest{
				Flag:         tt.flag,
				Queued:       tt.queued,
				ScaleToQueue: tt.scale,
			})
			if (err != nil) != tt.wantError {
				t.Fatalf("err = %v, wantError %t", err, tt.wantError)
			}
			if tt.wantErrorMessage != "" && err.Error() != tt.wantErrorMessage {
				t.Fatalf("err = %q, want %q", err, tt.wantErrorMessage)
			}
			if !tt.wantError && got != tt.want {
				t.Fatalf("got %d, want %d", got, tt.want)
			}
		})
	}
}
