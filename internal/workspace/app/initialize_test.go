package app

import (
	"errors"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/workspace/domain"
)

type recordingInitializer struct {
	dir string
	err error
}

func (r *recordingInitializer) Initialize(dir string) error {
	r.dir = dir
	return r.err
}

func TestRunInitializesWorkspace(t *testing.T) {
	initializer := &recordingInitializer{}
	service := NewService(initializer)

	result, err := service.Run(domain.Request{Dir: "/tmp/project"})
	if err != nil {
		t.Fatal(err)
	}
	if initializer.dir != "/tmp/project" {
		t.Fatalf("initialized directory = %q, want /tmp/project", initializer.dir)
	}
	if result.Path != "/tmp/project" {
		t.Fatalf("result path = %q, want /tmp/project", result.Path)
	}
}

func TestRunReturnsInitializerError(t *testing.T) {
	wantErr := errors.New("disk unavailable")
	service := NewService(&recordingInitializer{err: wantErr})

	if _, err := service.Run(domain.Request{Dir: "/tmp/project"}); !errors.Is(err, wantErr) {
		t.Fatalf("Run() error = %v, want wrapped %v", err, wantErr)
	}
}

func TestRunRequiresDirectory(t *testing.T) {
	service := NewService(&recordingInitializer{})
	if _, err := service.Run(domain.Request{}); err == nil {
		t.Fatal("Run() error = nil, want directory validation error")
	}
}
