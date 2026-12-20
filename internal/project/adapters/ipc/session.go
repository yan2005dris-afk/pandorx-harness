package ipc

import (
	"context"
	"net"
	"sync"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// State is the connection state of a session, as a UI shows it.
type State string

const (
	// StateIdle: not started, or stopped by the user.
	StateIdle State = "idle"
	// StateConnected: the broker accepted and events are live.
	StateConnected State = "connected"
	// StateStale: the stream is retrying; the kept data may be outdated.
	StateStale State = "stale"
	// StateClosed: a permanent failure ended the stream.
	StateClosed State = "closed"
)

// DefaultSessionEvents bounds the event window a session keeps in memory.
const DefaultSessionEvents = 500

// Snapshot is the bounded view a UI reads from a session: the state, whether
// the data may be outdated, the confirmed cursor and the newest events.
type Snapshot struct {
	JobID  string                     `json:"job_id"`
	State  State                      `json:"state"`
	Stale  bool                       `json:"stale"`
	Cursor int64                      `json:"cursor"`
	Events []project.DelegateJobEvent `json:"events"`
}

// Session follows one Job's event stream for a UI. It keeps a bounded window
// of the newest events, exposes the connection state honestly (stale while it
// retries) and persists the confirmed cursor through the client. It never
// opens the workspace database.
type Session struct {
	// OnState, when set, is called after every state change so a UI can push
	// it as an event. It runs outside the lock.
	OnState func(State)

	mu     sync.Mutex
	jobID  string
	dial   func(context.Context) (net.Conn, error)
	client *jobSubscriptionClient
	state  State
	cursor int64
	events []project.DelegateJobEvent
	max    int
	cancel context.CancelFunc
	done   chan struct{}
}

// NewSession wires a session over one Job. dial and store are the transport
// and cursor persistence the client already uses.
func NewSession(dial func(context.Context) (net.Conn, error), store CursorStore, jobID string) *Session {
	s := &Session{jobID: jobID, dial: dial, state: StateIdle, max: DefaultSessionEvents}
	s.client = &jobSubscriptionClient{Dial: s.dialConn, JobID: jobID, Store: store, Consume: s.consume, Observe: s}
	return s
}

// Start follows the stream until Stop or a permanent failure. Starting twice
// is a no-op, not an error: a UI may remount and reconnect.
func (s *Session) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel, s.done = cancel, make(chan struct{})
	done := s.done
	s.mu.Unlock()
	s.setState(StateStale)

	go func() {
		defer close(done)
		err := s.client.Run(runCtx)
		s.mu.Lock()
		switch {
		case runCtx.Err() != nil:
			s.state = StateIdle
		case err != nil:
			s.state = StateClosed
		default:
			s.state = StateClosed
		}
		s.cancel = nil
		s.mu.Unlock()
	}()
	return nil
}

// Stop ends the stream and waits for it. Stopping a stopped session is a
// no-op.
func (s *Session) Stop() {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

// Snapshot returns a copy of the bounded view.
func (s *Session) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Snapshot{
		JobID: s.jobID, State: s.state, Stale: s.state != StateConnected,
		Cursor: s.cursor, Events: append([]project.DelegateJobEvent(nil), s.events...),
	}
}

// Connected marks the stream live.
func (s *Session) Connected() { s.setState(StateConnected) }

// Disconnected marks the data stale until the client reconnects.
func (s *Session) Disconnected(error) { s.setState(StateStale) }

func (s *Session) setState(state State) {
	s.mu.Lock()
	changed := s.state != state
	s.state = state
	notify := s.OnState
	s.mu.Unlock()
	if changed && notify != nil {
		notify(state)
	}
}

// dialConn marks the data stale while a connection cannot be opened.
func (s *Session) dialConn(ctx context.Context) (net.Conn, error) {
	conn, err := s.dial(ctx)
	if err != nil {
		s.setState(StateStale)
	}
	return conn, err
}

// consume keeps the newest events and the confirmed cursor in bounded memory.
func (s *Session) consume(_ context.Context, event project.DelegateJobEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cursor = event.Cursor
	s.events = append(s.events, event)
	if len(s.events) > s.max {
		s.events = append([]project.DelegateJobEvent(nil), s.events[len(s.events)-s.max:]...)
	}
	return nil
}
