package delegation

import (
	"context"
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

type deniedAuthorization struct{}

func (deniedAuthorization) DelegationAllowed(context.Context) (bool, error) {
	return false, nil
}

type allowedAuthorization struct{}

func (allowedAuthorization) DelegationAllowed(context.Context) (bool, error) {
	return true, nil
}

type unusedCatalog struct{}

func (unusedCatalog) ListSkills(context.Context) ([]capabilities.Skill, error) {
	return nil, nil
}

func (unusedCatalog) ListMCPServers(context.Context) ([]capabilities.MCPServer, error) {
	return nil, nil
}

func (unusedCatalog) ListAgentProfiles(context.Context) ([]capabilities.AgentProfile, error) {
	return nil, nil
}

func (unusedCatalog) GetAgentProfile(context.Context, string) (capabilities.AgentProfile, error) {
	return capabilities.AgentProfile{}, nil
}

type unusedLineageSink struct{}

func (unusedLineageSink) Save(context.Context, *orchdomain.Lineage) error {
	return nil
}

func (unusedLineageSink) Load(context.Context, string) (*orchdomain.Lineage, error) {
	return nil, nil
}

func TestServiceExecuteFailsClosedWhenDelegationIsUnauthorized(t *testing.T) {
	tests := []struct {
		name    string
		service *DelegateService
		request DelegateRequest
		wantErr string
		wantIs  error
	}{
		{
			name: "unauthorized",
			service: NewDelegateService(runner.DelegateConfig{
				Catalog:       unusedCatalog{},
				Sink:          unusedLineageSink{},
				Authorization: deniedAuthorization{},
			}),
			request: DelegateRequest{Role: "implementer", Task: "make a change"},
			wantErr: "not authorized",
			wantIs:  runner.ErrNotAuthorized,
		},
		{name: "missing service", wantErr: "service is not configured", wantIs: runner.ErrServiceNotConfigured},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := test.service.Execute(context.Background(), test.request)
			if err == nil {
				t.Fatalf("Execute() error = nil, want %q", test.wantErr)
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("Execute() error = %q, want it to contain %q", err, test.wantErr)
			}
			if !errors.Is(err, test.wantIs) {
				t.Fatalf("Execute() error = %v, want errors.Is(_, %v)", err, test.wantIs)
			}
		})
	}
}

func TestServiceExecuteReturnsStablePortErrors(t *testing.T) {
	tests := []struct {
		name    string
		config  runner.DelegateConfig
		request DelegateRequest
	}{
		{
			name:    "missing job store",
			config:  runner.DelegateConfig{Authorization: allowedAuthorization{}},
			request: DelegateRequest{Role: "implementer", Task: "make a change", Background: true},
		},
		{
			name:    "missing catalog",
			config:  runner.DelegateConfig{Authorization: allowedAuthorization{}},
			request: DelegateRequest{Role: "implementer", Task: "make a change"},
		},
		{
			name:    "missing lineage sink",
			config:  runner.DelegateConfig{Authorization: allowedAuthorization{}, Catalog: unusedCatalog{}},
			request: DelegateRequest{Role: "implementer", Task: "make a change"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewDelegateService(test.config).Execute(context.Background(), test.request)
			if !errors.Is(err, runner.ErrPortUnavailable) {
				t.Fatalf("Execute() error = %v, want ErrPortUnavailable", err)
			}
		})
	}
}

func TestServiceExecuteDenialStopsBeforeOtherPorts(t *testing.T) {
	catalog := &recordingCatalog{}
	sink := &recordingLineageSink{}
	service := NewDelegateService(runner.DelegateConfig{
		Catalog:       catalog,
		Sink:          sink,
		Authorization: deniedAuthorization{},
	})

	_, err := service.Execute(context.Background(), DelegateRequest{Role: "implementer", Task: "make a change"})
	if !errors.Is(err, runner.ErrNotAuthorized) {
		t.Fatalf("Execute() error = %v, want ErrNotAuthorized", err)
	}
	if catalog.calls != 0 {
		t.Errorf("catalog calls = %d, want 0 after authorization denial", catalog.calls)
	}
	if sink.loads != 0 || sink.saves != 0 {
		t.Errorf("lineage calls = load %d/save %d, want none after authorization denial", sink.loads, sink.saves)
	}
}

type recordingCatalog struct{ calls int }

func (c *recordingCatalog) ListSkills(context.Context) ([]capabilities.Skill, error) {
	c.calls++
	return nil, nil
}

func (c *recordingCatalog) ListMCPServers(context.Context) ([]capabilities.MCPServer, error) {
	c.calls++
	return nil, nil
}

func (c *recordingCatalog) ListAgentProfiles(context.Context) ([]capabilities.AgentProfile, error) {
	c.calls++
	return nil, nil
}

func (c *recordingCatalog) GetAgentProfile(context.Context, string) (capabilities.AgentProfile, error) {
	c.calls++
	return capabilities.AgentProfile{}, nil
}

type recordingLineageSink struct{ loads, saves int }

func (s *recordingLineageSink) Save(context.Context, *orchdomain.Lineage) error {
	s.saves++
	return nil
}

func (s *recordingLineageSink) Load(context.Context, string) (*orchdomain.Lineage, error) {
	s.loads++
	return nil, nil
}

type queuedLimitCatalog struct{}

func (queuedLimitCatalog) ListSkills(context.Context) ([]capabilities.Skill, error) {
	return nil, nil
}

func (queuedLimitCatalog) ListMCPServers(context.Context) ([]capabilities.MCPServer, error) {
	return nil, nil
}

func (queuedLimitCatalog) ListAgentProfiles(context.Context) ([]capabilities.AgentProfile, error) {
	return []capabilities.AgentProfile{{ID: "implementer", Provider: "fake", Model: "test"}}, nil
}

func (queuedLimitCatalog) GetAgentProfile(context.Context, string) (capabilities.AgentProfile, error) {
	return capabilities.AgentProfile{ID: "implementer", Provider: "fake", Model: "test"}, nil
}

type queuedLimitProvider struct{}

func (queuedLimitProvider) Name() string { return "fake" }

func (queuedLimitProvider) Complete(context.Context, runner.ProviderRequest) (runner.ProviderResponse, error) {
	return runner.ProviderResponse{}, nil
}

func (queuedLimitProvider) CountChangedLines(string, string) int { return 0 }

func TestServiceExecuteEnforcesMaxQueuedLimit(t *testing.T) {
	tests := []struct {
		name         string
		queued       int
		maxQueued    int
		wantErr      string
		wantEnqueued int
	}{
		{name: "at limit", queued: 3, maxQueued: 3, wantErr: "delegate: too many queued jobs (3): maximum is 3"},
		{name: "over limit", queued: 4, maxQueued: 3, wantErr: "delegate: too many queued jobs (4): maximum is 3"},
		{name: "below limit", queued: 2, maxQueued: 3, wantEnqueued: 1},
		{name: "zero is unlimited", queued: 10, maxQueued: 0, wantEnqueued: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &capacityJobs{queued: test.queued}
			service := NewDelegateService(runner.DelegateConfig{
				Authorization: allowedAuthorization{},
				Catalog:       queuedLimitCatalog{},
				Jobs:          store,
				MaxQueued:     test.maxQueued,
				Providers:     map[string]runner.Provider{"fake": queuedLimitProvider{}},
			})

			_, err := service.Execute(context.Background(), DelegateRequest{
				Role:       "implementer",
				Task:       "characterize queue limit",
				Background: true,
			})
			if test.wantErr != "" {
				if err == nil || err.Error() != test.wantErr {
					t.Fatalf("Execute() error = %v, want %q", err, test.wantErr)
				}
			} else if err != nil {
				t.Fatalf("Execute() error = %v, want nil", err)
			}
			if store.enqueued != test.wantEnqueued {
				t.Fatalf("enqueued jobs = %d, want %d", store.enqueued, test.wantEnqueued)
			}
			if test.wantEnqueued > 0 && store.maxAttempts != int(jobs.DelegateRecoveryDefaultMaxAttempts) {
				t.Fatalf("enqueued max attempts = %d, want default %d", store.maxAttempts, jobs.DelegateRecoveryDefaultMaxAttempts)
			}
			if test.wantEnqueued > 0 && store.executionTimeout != int64(jobs.DefaultExecutionTimeout/time.Millisecond) {
				t.Fatalf("enqueued execution timeout = %d, want default %d", store.executionTimeout, jobs.DefaultExecutionTimeout/time.Millisecond)
			}
		})
	}
}

func TestServiceExecuteResolvesExecutionTimeout(t *testing.T) {
	requested := func(d time.Duration) *time.Duration { return &d }
	for _, test := range []struct {
		name    string
		timeout *time.Duration
		want    int64
	}{
		{name: "omitted keeps the default", want: int64(jobs.DefaultExecutionTimeout / time.Millisecond)},
		{name: "zero disables", timeout: requested(0), want: 0},
		{name: "positive caps", timeout: requested(90 * time.Minute), want: int64(90 * time.Minute / time.Millisecond)},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &capacityJobs{}
			service := NewDelegateService(runner.DelegateConfig{
				Authorization: allowedAuthorization{},
				Catalog:       queuedLimitCatalog{},
				Jobs:          store,
				Providers:     map[string]runner.Provider{"fake": queuedLimitProvider{}},
			})
			if _, err := service.Execute(context.Background(), DelegateRequest{Role: "implementer", Task: "resolve timeout", Background: true, ExecutionTimeout: test.timeout}); err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			if store.executionTimeout != test.want {
				t.Fatalf("enqueued execution timeout = %d, want %d", store.executionTimeout, test.want)
			}
		})
	}

	invalid := -time.Second
	store := &capacityJobs{}
	service := NewDelegateService(runner.DelegateConfig{
		Authorization: allowedAuthorization{},
		Catalog:       queuedLimitCatalog{},
		Jobs:          store,
		Providers:     map[string]runner.Provider{"fake": queuedLimitProvider{}},
	})
	if _, err := service.Execute(context.Background(), DelegateRequest{Role: "implementer", Task: "invalid", Background: true, ExecutionTimeout: &invalid}); err == nil || !strings.Contains(err.Error(), "execution timeout") {
		t.Fatalf("negative execution timeout error = %v, want rejection", err)
	}
	if store.enqueued != 0 {
		t.Fatal("an invalid execution timeout was enqueued")
	}
	if _, err := service.Execute(context.Background(), DelegateRequest{Role: "implementer", Task: "foreground", ExecutionTimeout: requested(time.Minute)}); err == nil || !strings.Contains(err.Error(), "requires background") {
		t.Fatalf("foreground execution timeout error = %v, want rejection", err)
	}
}
