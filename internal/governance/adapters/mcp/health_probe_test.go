package mcp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/provisioner"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestStdioHealth(t *testing.T) {
	t.Setenv("PANDORX_HEALTH_TEST_SECRET", "fixture-private-value")
	for _, tc := range []struct {
		mode string
		want provisioner.HealthStatus
	}{
		{"valid", provisioner.HealthHealthy},
		{"eof", provisioner.HealthUnhealthy},
		{"hang", provisioner.HealthUnhealthy},
		{"missing", provisioner.HealthBinaryMissing},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			ctx := context.Background()
			if tc.mode == "hang" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
				defer cancel()
			}
			server := governance.MCPServer{ID: "fixture", Transport: governance.MCPTransportStdio,
				Command: []string{os.Args[0], "-test.run=^TestHealthFixture$", "--", tc.mode},
				EnvRefs: map[string]string{"FIXTURE_TOKEN": "env://PANDORX_HEALTH_TEST_SECRET"}}
			if tc.mode == "missing" {
				server.Command[0] = "pandorx-test-missing-binary"
			}
			report := provisioner.ProbeHealth(ctx, HealthProbeMCP{}, server, t.TempDir())
			if report.Status != tc.want {
				t.Fatalf("got %+v, want %s", report, tc.want)
			}
			assertStdioHealth(t, tc.mode, report)
		})
	}
}

func assertStdioHealth(t *testing.T, mode string, report provisioner.HealthReport) {
	t.Helper()
	switch mode {
	case "valid":
		if report.Tools != 1 {
			t.Fatalf("tool count = %d", report.Tools)
		}
	case "eof":
		if !strings.Contains(report.Error, "initialize") || !strings.Contains(report.Stderr, "fixture stopped [redacted]") ||
			strings.Contains(report.Stderr, "fixture-private-value") {
			t.Fatalf("missing redacted diagnostic: %+v", report)
		}
	case "hang":
		if !strings.Contains(report.Error, context.DeadlineExceeded.Error()) || report.Duration > time.Second {
			t.Fatalf("expected bounded timeout: %+v", report)
		}
	}
}

func healthFixture() *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{Name: "fixture", Version: "1"}, nil)
	server.AddTool(&sdk.Tool{Name: "fixture_tool", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			panic("health probes must not call tools")
		})
	return server
}

func TestHealthFixture(t *testing.T) {
	if len(os.Args) < 4 || os.Args[2] != "--" {
		return
	}
	switch os.Args[3] {
	case "valid":
		if err := healthFixture().Run(context.Background(), &sdk.StdioTransport{}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	case "eof":
		fmt.Fprintln(os.Stderr, "fixture stopped", os.Getenv("FIXTURE_TOKEN"))
		os.Exit(1)
	case "hang":
		time.Sleep(10 * time.Second)
		os.Exit(1)
	}
}

func TestRemoteHealth(t *testing.T) {
	for _, tc := range []struct {
		name      string
		transport governance.MCPTransport
		handler   http.Handler
		want      provisioner.HealthStatus
	}{
		{"streamable", governance.MCPTransportHTTP, sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return healthFixture() }, nil), provisioner.HealthHealthy},
		{"SSE", governance.MCPTransportSSE, sdk.NewSSEHandler(func(*http.Request) *sdk.Server { return healthFixture() }, nil), provisioner.HealthHealthy},
		{"plain HTTP success", governance.MCPTransportHTTP, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") }), provisioner.HealthUnhealthy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.handler)
			defer server.Close()
			report := provisioner.ProbeHealth(context.Background(), HealthProbeMCP{},
				governance.MCPServer{Transport: tc.transport, URL: server.URL}, "")
			if report.Status != tc.want || (tc.want == provisioner.HealthHealthy && report.Tools != 1) {
				t.Fatalf("unexpected report: %+v", report)
			}
		})
	}
}
