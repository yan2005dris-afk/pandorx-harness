//go:build linux || darwin

package main

import (
	"context"
	"fmt"
	"net"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

const jobUnixClientProtocol = jobSubscriptionClientProtocol

type jobUnixClient struct {
	*jobSubscriptionClient
	socketPath string
	jobID      string
	store      *jobCursorStore
}

func newJobUnixClient(socketPath, workspace, dbPath, jobID string, consume func(context.Context, project.DelegateJobEvent) error) (*jobUnixClient, error) {
	if socketPath == "" || jobID == "" {
		return nil, fmt.Errorf("job unix client requires socket and job id")
	}
	store, err := newJobCursorStore(workspace, dbPath, jobID, jobUnixClientProtocol+"/1", "job_id")
	if err != nil {
		return nil, err
	}
	client := &jobSubscriptionClient{
		dial: func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
		},
		jobID:   jobID,
		store:   store,
		consume: consume,
	}
	return &jobUnixClient{jobSubscriptionClient: client, socketPath: socketPath, jobID: jobID, store: store}, nil
}

func decodeJobUnixJSON(frame []byte, target any) error {
	return decodeJobSubscriptionJSON(frame, target)
}
