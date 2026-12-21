package main

import (
	"context"
	"errors"
	"net"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	ipc "github.com/yan2005dris-afk/pandorx/pkg/ipc"
)

// SessionService is the Wails-bound surface of one job subscription: the
// frontend starts it, reads a snapshot and stops it. It speaks IPC only and
// never opens the workspace database.
type SessionService struct {
	// dial is the transport; nil dials the Unix socket of the workspace. It
	// is a field so tests can inject a stream.
	dial func(ctx context.Context, socketPath string) (net.Conn, error)

	mu      sync.Mutex
	session *ipc.Session
}

// NewSessionService returns a service without an active session.
func NewSessionService() *SessionService { return &SessionService{} }

// Start follows the events of one Job over its local endpoint. It is a no-op
// when a session is already running: the UI may remount.
func (s *SessionService) Start(jobID, socketPath, workspace, dbPath string) error {
	store, err := ipc.NewCursorStore(workspace, dbPath, jobID, ipc.Protocol+"/1", "job_id")
	if err != nil {
		return err
	}
	dial := s.dial
	if dial == nil {
		dial = func(ctx context.Context, socketPath string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
		}
	}
	session := ipc.NewSession(func(ctx context.Context) (net.Conn, error) {
		return dial(ctx, socketPath)
	}, store, jobID)
	session.OnState = func(state ipc.State) {
		if app := application.Get(); app != nil {
			app.Event.Emit("session:state", state)
		}
	}

	s.mu.Lock()
	if s.session != nil {
		s.mu.Unlock()
		return nil
	}
	s.session = session
	s.mu.Unlock()
	return session.Start(context.Background())
}

// Snapshot returns the bounded view the UI renders.
func (s *SessionService) Snapshot() ipc.Snapshot {
	s.mu.Lock()
	session := s.session
	s.mu.Unlock()
	if session == nil {
		return ipc.Snapshot{State: ipc.StateIdle, Stale: true, Events: nil}
	}
	return session.Snapshot()
}

// errNoSession is the error of a call without a running subscription.
var errNoSession = errors.New("no session is running")

// live returns the running session or the error of a call without one.
func (s *SessionService) live() (*ipc.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session == nil {
		return nil, errNoSession
	}
	return s.session, nil
}

// Answer sends the human answer to the checkpoint of the followed Job over
// the live subscription. The broker applies it: the UI gets the acceptance,
// never a claimed transition, and the workspace database is never opened.
func (s *SessionService) Answer(answer string) (ipc.AnswerAccepted, error) {
	session, err := s.live()
	if err != nil {
		return ipc.AnswerAccepted{}, err
	}
	return session.Answer(context.Background(), answer)
}

// Checkpoint returns the current question of the followed Job: the broker
// sends it, so the workspace database is never opened here.
func (s *SessionService) Checkpoint() (ipc.Checkpoint, error) {
	session, err := s.live()
	if err != nil {
		return ipc.Checkpoint{}, err
	}
	return session.Checkpoint(context.Background())
}

// AnswerSelections answers a multi-select checkpoint with the chosen options.
func (s *SessionService) AnswerSelections(selections []string) (ipc.AnswerAccepted, error) {
	session, err := s.live()
	if err != nil {
		return ipc.AnswerAccepted{}, err
	}
	return session.AnswerSelections(context.Background(), selections)
}

// Tasks lists the workspace tasks over the session.
func (s *SessionService) Tasks(status string) (ipc.TaskList, error) {
	session, err := s.live()
	if err != nil {
		return ipc.TaskList{}, err
	}
	return session.Tasks(context.Background(), status)
}

// Task reads one task by slug with its plan and subtasks.
func (s *SessionService) Task(slug string) (ipc.TaskDetail, error) {
	session, err := s.live()
	if err != nil {
		return ipc.TaskDetail{}, err
	}
	return session.Task(context.Background(), slug)
}

// Run reads one ExecutionRun by id.
func (s *SessionService) Run(id string) (ipc.Run, error) {
	session, err := s.live()
	if err != nil {
		return ipc.Run{}, err
	}
	return session.ReadRun(context.Background(), id)
}

// Conversation reads one conversation with its newest messages.
func (s *SessionService) Conversation(id string) (ipc.Conversation, error) {
	session, err := s.live()
	if err != nil {
		return ipc.Conversation{}, err
	}
	return session.ReadConversation(context.Background(), id)
}

// AuthorizeRun asks the broker to authorize and dispatch one run of a task.
func (s *SessionService) AuthorizeRun(request ipc.RunAuthorizationRequest) (ipc.Run, error) {
	session, err := s.live()
	if err != nil {
		return ipc.Run{}, err
	}
	return session.AuthorizeRun(context.Background(), request)
}

// ReviewJob sends one review decision over the followed Job.
func (s *SessionService) ReviewJob(request ipc.ReviewDecisionRequest) (ipc.ReviewDecisionResult, error) {
	session, err := s.live()
	if err != nil {
		return ipc.ReviewDecisionResult{}, err
	}
	return session.ReviewJob(context.Background(), request)
}

// Stop ends the subscription and waits for it.
func (s *SessionService) Stop() {
	s.mu.Lock()
	session := s.session
	s.session = nil
	s.mu.Unlock()
	if session != nil {
		session.Stop()
	}
}
