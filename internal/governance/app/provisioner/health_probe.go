package provisioner

import (
	"context"
	"errors"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

type HealthStatus string

const (
	HealthHealthy       HealthStatus = "healthy"
	HealthUnhealthy     HealthStatus = "unhealthy"
	HealthBinaryMissing HealthStatus = "binary_missing"
)

var ErrProbeBinaryMissing = errors.New("MCP executable missing")

type HealthReport struct {
	Status   HealthStatus
	Tools    int
	Duration time.Duration
	Error    string
	Stderr   string
}

// HealthProber opens a session and counts the tools the server advertises.
type HealthProber interface {
	Probe(ctx context.Context, server governance.MCPServer, workspaceDir string) (tools int, stderr string, err error)
}

func ProbeHealth(ctx context.Context, prober HealthProber, server governance.MCPServer, workspaceDir string) HealthReport {
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	tools, stderr, err := prober.Probe(ctx, server, workspaceDir)
	report := HealthReport{Status: HealthHealthy, Tools: tools, Duration: time.Since(started), Stderr: stderr}
	if err != nil {
		report.Status = HealthUnhealthy
		report.Error = err.Error()
		if errors.Is(err, ErrProbeBinaryMissing) {
			report.Status = HealthBinaryMissing
		}
	}
	return report
}
