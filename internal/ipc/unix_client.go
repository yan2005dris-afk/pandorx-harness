//go:build linux || darwin

package ipc

import (
	"context"
	"fmt"
	"net"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	ipcclient "github.com/yan2005dris-afk/pandorx/pkg/ipc"
)

const jobUnixClientProtocol = ipcclient.Protocol

type jobUnixClient struct {
	*ipcclient.Client
	socketPath string
	jobID      string
	store      *ipcclient.FileCursorStore
}

func newJobUnixClient(socketPath, workspace, dbPath, jobID string, consume func(context.Context, project.DelegateJobEvent) error) (*jobUnixClient, error) {
	if socketPath == "" || jobID == "" {
		return nil, fmt.Errorf("job unix client requires socket and job id")
	}
	store, err := ipcclient.NewCursorStore(workspace, dbPath, jobID, jobUnixClientProtocol+"/1", "job_id")
	if err != nil {
		return nil, err
	}
	client := &ipcclient.Client{
		Dial: func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
		},
		JobID:   jobID,
		Store:   store,
		Consume: consume,
	}
	return &jobUnixClient{Client: client, socketPath: socketPath, jobID: jobID, store: store}, nil
}

func decodeJobUnixJSON(frame []byte, target any) error {
	return ipcclient.DecodeJSON(frame, target)
}
