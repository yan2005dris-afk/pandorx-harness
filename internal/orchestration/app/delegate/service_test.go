package delegate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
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

func (unusedCatalog) ListSkills(context.Context) ([]governance.Skill, error) {
	return nil, nil
}

func (unusedCatalog) ListMCPServers(context.Context) ([]governance.MCPServer, error) {
	return nil, nil
}

func (unusedCatalog) ListAgentProfiles(context.Context) ([]governance.AgentProfile, error) {
	return nil, nil
}

func (unusedCatalog) GetAgentProfile(context.Context, string) (governance.AgentProfile, error) {
	return governance.AgentProfile{}, nil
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
		service *Service
		request Request
		wantErr string
		wantIs  error
	}{
		{
			name: "unauthorized",
			service: NewService(Config{
				Catalog:       unusedCatalog{},
				Sink:          unusedLineageSink{},
				Authorization: deniedAuthorization{},
			}),
			request: Request{Role: "implementer", Task: "make a change"},
			wantErr: "not authorized",
			wantIs:  ErrNotAuthorized,
		},
		{name: "missing service", wantErr: "service is not configured", wantIs: ErrServiceNotConfigured},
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
		config  Config
		request Request
	}{
		{
			name:    "missing job store",
			config:  Config{Authorization: allowedAuthorization{}},
			request: Request{Role: "implementer", Task: "make a change", Background: true},
		},
		{
			name:    "missing catalog",
			config:  Config{Authorization: allowedAuthorization{}},
			request: Request{Role: "implementer", Task: "make a change"},
		},
		{
			name:    "missing lineage sink",
			config:  Config{Authorization: allowedAuthorization{}, Catalog: unusedCatalog{}},
			request: Request{Role: "implementer", Task: "make a change"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewService(test.config).Execute(context.Background(), test.request)
			if !errors.Is(err, ErrPortUnavailable) {
				t.Fatalf("Execute() error = %v, want ErrPortUnavailable", err)
			}
		})
	}
}

func TestServiceExecuteDenialStopsBeforeOtherPorts(t *testing.T) {
	catalog := &recordingCatalog{}
	sink := &recordingLineageSink{}
	service := NewService(Config{
		Catalog:       catalog,
		Sink:          sink,
		Authorization: deniedAuthorization{},
	})

	_, err := service.Execute(context.Background(), Request{Role: "implementer", Task: "make a change"})
	if !errors.Is(err, ErrNotAuthorized) {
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

func (c *recordingCatalog) ListSkills(context.Context) ([]governance.Skill, error) {
	c.calls++
	return nil, nil
}

func (c *recordingCatalog) ListMCPServers(context.Context) ([]governance.MCPServer, error) {
	c.calls++
	return nil, nil
}

func (c *recordingCatalog) ListAgentProfiles(context.Context) ([]governance.AgentProfile, error) {
	c.calls++
	return nil, nil
}

func (c *recordingCatalog) GetAgentProfile(context.Context, string) (governance.AgentProfile, error) {
	c.calls++
	return governance.AgentProfile{}, nil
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

func (queuedLimitCatalog) ListSkills(context.Context) ([]governance.Skill, error) {
	return nil, nil
}

func (queuedLimitCatalog) ListMCPServers(context.Context) ([]governance.MCPServer, error) {
	return nil, nil
}

func (queuedLimitCatalog) ListAgentProfiles(context.Context) ([]governance.AgentProfile, error) {
	return []governance.AgentProfile{{ID: "implementer", Provider: "fake", Model: "test"}}, nil
}

func (queuedLimitCatalog) GetAgentProfile(context.Context, string) (governance.AgentProfile, error) {
	return governance.AgentProfile{ID: "implementer", Provider: "fake", Model: "test"}, nil
}

type queuedLimitProvider struct{}

func (queuedLimitProvider) Name() string { return "fake" }

func (queuedLimitProvider) Complete(context.Context, run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	return run_flow.ProviderResponse{}, nil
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
			jobs := &capacityJobs{queued: test.queued}
			service := NewService(Config{
				Authorization: allowedAuthorization{},
				Catalog:       queuedLimitCatalog{},
				Jobs:          jobs,
				MaxQueued:     test.maxQueued,
				Providers:     map[string]run_flow.Provider{"fake": queuedLimitProvider{}},
			})

			_, err := service.Execute(context.Background(), Request{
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
			if jobs.enqueued != test.wantEnqueued {
				t.Fatalf("enqueued jobs = %d, want %d", jobs.enqueued, test.wantEnqueued)
			}
			if test.wantEnqueued > 0 && jobs.maxAttempts != int(project.DelegateRecoveryDefaultMaxAttempts) {
				t.Fatalf("enqueued max attempts = %d, want default %d", jobs.maxAttempts, project.DelegateRecoveryDefaultMaxAttempts)
			}
			if test.wantEnqueued > 0 && jobs.executionTimeout != int64(project.DefaultExecutionTimeout/time.Millisecond) {
				t.Fatalf("enqueued execution timeout = %d, want default %d", jobs.executionTimeout, project.DefaultExecutionTimeout/time.Millisecond)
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
		{name: "omitted keeps the default", want: int64(project.DefaultExecutionTimeout / time.Millisecond)},
		{name: "zero disables", timeout: requested(0), want: 0},
		{name: "positive caps", timeout: requested(90 * time.Minute), want: int64(90 * time.Minute / time.Millisecond)},
	} {
		t.Run(test.name, func(t *testing.T) {
			jobs := &capacityJobs{}
			service := NewService(Config{
				Authorization: allowedAuthorization{},
				Catalog:       queuedLimitCatalog{},
				Jobs:          jobs,
				Providers:     map[string]run_flow.Provider{"fake": queuedLimitProvider{}},
			})
			if _, err := service.Execute(context.Background(), Request{Role: "implementer", Task: "resolve timeout", Background: true, ExecutionTimeout: test.timeout}); err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			if jobs.executionTimeout != test.want {
				t.Fatalf("enqueued execution timeout = %d, want %d", jobs.executionTimeout, test.want)
			}
		})
	}

	invalid := -time.Second
	jobs := &capacityJobs{}
	service := NewService(Config{
		Authorization: allowedAuthorization{},
		Catalog:       queuedLimitCatalog{},
		Jobs:          jobs,
		Providers:     map[string]run_flow.Provider{"fake": queuedLimitProvider{}},
	})
	if _, err := service.Execute(context.Background(), Request{Role: "implementer", Task: "invalid", Background: true, ExecutionTimeout: &invalid}); err == nil || !strings.Contains(err.Error(), "execution timeout") {
		t.Fatalf("negative execution timeout error = %v, want rejection", err)
	}
	if jobs.enqueued != 0 {
		t.Fatal("an invalid execution timeout was enqueued")
	}
	if _, err := service.Execute(context.Background(), Request{Role: "implementer", Task: "foreground", ExecutionTimeout: requested(time.Minute)}); err == nil || !strings.Contains(err.Error(), "requires background") {
		t.Fatalf("foreground execution timeout error = %v, want rejection", err)
	}
}
