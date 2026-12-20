package ipc

import (
	"context"
	"encoding/json"
	"net"
	"sync"
)

// rpcOutcome is what the read loop hands to a waiting request: the raw frame
// or the error that ended the session.
type rpcOutcome struct {
	frame []byte
	err   error
}

// liveSession is one accepted connection: it writes requests and matches
// their responses by request id while the read loop keeps streaming events.
type liveSession struct {
	conn    net.Conn
	writeMu sync.Mutex
	mu      sync.Mutex
	pending map[string]chan rpcOutcome
	failed  error
}

func newLiveSession(conn net.Conn) *liveSession {
	return &liveSession{conn: conn, pending: map[string]chan rpcOutcome{}}
}

// send writes one request and waits for the response with its id or for the
// session to end. The caller owns ctx.
func (l *liveSession) send(ctx context.Context, id string, frame []byte) (*RPCResponse, error) {
	outcome := make(chan rpcOutcome, 1)
	l.mu.Lock()
	if l.failed != nil {
		err := l.failed
		l.mu.Unlock()
		return nil, err
	}
	l.pending[id] = outcome
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		delete(l.pending, id)
		l.mu.Unlock()
	}()

	l.writeMu.Lock()
	_, err := l.conn.Write(append(frame, '\n'))
	l.writeMu.Unlock()
	if err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-outcome:
		if result.err != nil {
			return nil, result.err
		}
		var response RPCResponse
		if err := DecodeJSON(result.frame, &response); err != nil {
			return nil, err
		}
		return &response, nil
	}
}

// deliver routes one response frame to its waiting request. It reports false
// when the id matches nothing: the stream is then not following the protocol.
func (l *liveSession) deliver(frame []byte) bool {
	var response RPCResponse
	if err := DecodeJSON(frame, &response); err != nil {
		return false
	}
	var id string
	if err := json.Unmarshal(response.ID, &id); err != nil {
		return false
	}
	l.mu.Lock()
	outcome := l.pending[id]
	l.mu.Unlock()
	if outcome == nil {
		return false
	}
	outcome <- rpcOutcome{frame: frame}
	return true
}

// fail wakes every waiting request with err and refuses new ones.
func (l *liveSession) fail(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failed == nil {
		l.failed = err
	}
	for id, outcome := range l.pending {
		delete(l.pending, id)
		outcome <- rpcOutcome{err: l.failed}
	}
}

// setLive records the accepted connection.
func (c *jobSubscriptionClient) setLive(live *liveSession) {
	c.liveMu.Lock()
	c.live = live
	c.liveMu.Unlock()
}

// clearLive forgets the connection only if it is still the current one.
func (c *jobSubscriptionClient) clearLive(live *liveSession) {
	c.liveMu.Lock()
	if c.live == live {
		c.live = nil
	}
	c.liveMu.Unlock()
}
