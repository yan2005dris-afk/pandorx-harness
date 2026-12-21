package lsp

import (
	"bufio"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

const (
	// IdleTimeout is the production window for reusing a language server.
	IdleTimeout           = time.Minute
	settingsCheckInterval = 2 * time.Second
)

type serverSession struct {
	cmd           *exec.Cmd
	cancel        context.CancelFunc
	stdin         io.WriteCloser
	reader        *bufio.Reader
	nextID        int
	documents     map[string][sha256.Size]byte
	documentOrder []string
}

func startServer(root, executable string, args []string) (*serverSession, error) {
	lifetime, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(lifetime, executable, args...)
	cmd.Dir = root
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	interrupt := func() {
		cancel()
		_ = stdout.Close()
		_ = stdin.Close()
	}
	return &serverSession{cmd: cmd, cancel: interrupt, stdin: stdin, reader: bufio.NewReader(stdout)}, nil
}

func (s *serverSession) close(graceful bool) {
	if graceful {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		stop := context.AfterFunc(ctx, s.cancel)
		if _, err := s.request("shutdown", nil); err == nil {
			_ = s.notify("exit", nil)
		}
		_ = s.stdin.Close()
		_ = s.cmd.Wait()
		stop()
		cancel()
	} else {
		s.cancel()
		_ = s.stdin.Close()
		_ = s.cmd.Wait()
	}
	s.cancel()
}

func (s *serverSession) request(method string, params any) (map[string]any, error) {
	s.nextID++
	if err := writeJSONRPC(s.stdin, jsonrpcMessage{
		JSONRPC: "2.0", ID: intPtr(s.nextID), Method: method, Params: params,
	}); err != nil {
		return nil, err
	}
	return readResponse(s.reader, s.stdin, s.nextID)
}

func (s *serverSession) notify(method string, params any) error {
	return writeJSONRPC(s.stdin, jsonrpcMessage{JSONRPC: "2.0", Method: method, Params: params})
}

// openDocument keeps a small set of source files open so the server can reuse
// their analysis. Reopen a document when the contents on disk change.
func (s *serverSession) openDocument(document lspTextDocumentIdentifier, language string, src []byte) error {
	const maxOpenDocuments = 16
	digest := sha256.Sum256(src)
	previous, open := s.documents[document.URI]
	if open && previous == digest {
		return nil
	}
	if open {
		if err := s.closeDocument(document); err != nil {
			return err
		}
	} else if len(s.documentOrder) == maxOpenDocuments {
		oldest := lspTextDocumentIdentifier{URI: s.documentOrder[0]}
		if err := s.closeDocument(oldest); err != nil {
			return err
		}
		delete(s.documents, oldest.URI)
		s.documentOrder = s.documentOrder[1:]
	}
	if err := s.notify("textDocument/didOpen", map[string]any{
		"textDocument": lspTextDocumentItem{URI: document.URI, LanguageID: language, Version: 1, Text: string(src)},
	}); err != nil {
		return err
	}
	if s.documents == nil {
		s.documents = make(map[string][sha256.Size]byte)
	}
	if !open {
		s.documentOrder = append(s.documentOrder, document.URI)
	}
	s.documents[document.URI] = digest
	return nil
}

func (s *serverSession) closeDocument(document lspTextDocumentIdentifier) error {
	return s.notify("textDocument/didClose", map[string]any{"textDocument": document})
}

func (a *NavigationLSP) initialize(s *serverSession, isTypeScript bool) error {
	rootURI := toFileURI(a.WorkspaceRoot)
	params := lspInitializeParams{
		ProcessID: intPtr(os.Getpid()), RootURI: rootURI,
		WorkspaceFolders: []lspWorkspaceFolder{{URI: rootURI, Name: filepath.Base(a.WorkspaceRoot)}},
	}
	if isTypeScript {
		params.InitializationOptions = map[string]any{"tsserver": map[string]string{"useSyntaxServer": "never"}}
	}
	response, err := s.request("initialize", params)
	if err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	if rpcError, ok := response["error"].(map[string]any); ok {
		return fmt.Errorf("initialize: %v", rpcError["message"])
	}
	return s.notify("initialized", map[string]any{})
}

type sessionKey struct {
	executable string
	language   string
}

type sessionSlot struct {
	gate     chan struct{}
	server   *serverSession
	timer    *time.Timer
	lastUsed time.Time
}

type sessionPool struct {
	mu     sync.Mutex
	closed bool
	slots  map[sessionKey]*sessionSlot
}

func (p *sessionPool) acquire(ctx context.Context, key sessionKey) (*sessionSlot, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, fmt.Errorf("LSP session pool is closed")
	}
	if p.slots == nil {
		p.slots = make(map[sessionKey]*sessionSlot)
	}
	slot := p.slots[key]
	if slot == nil {
		slot = &sessionSlot{gate: make(chan struct{}, 1)}
		p.slots[key] = slot
	}
	p.mu.Unlock()

	select {
	case slot.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed || ctx.Err() != nil {
		slot.release()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("LSP session pool is closed")
	}
	return slot, nil
}

func (s *sessionSlot) release() { <-s.gate }

func (s *sessionSlot) discard(graceful bool) {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.server != nil {
		s.server.close(graceful)
		s.server = nil
	}
}

func (a *NavigationLSP) scheduleCleanup(slot *sessionSlot, key sessionKey) {
	if slot.timer != nil {
		slot.timer.Stop()
	}
	server := slot.server
	delay := time.Until(slot.lastUsed.Add(a.IdleAfter))
	if a.Settings != nil {
		delay = min(delay, settingsCheckInterval)
	}
	slot.timer = time.AfterFunc(delay, func() {
		slot.gate <- struct{}{}
		defer slot.release()
		if slot.server != server {
			return
		}
		if time.Since(slot.lastUsed) >= a.IdleAfter {
			slot.discard(true)
			return
		}
		if a.Settings != nil {
			enabled, err := a.Settings()
			if err == nil && !enabled[key.language] {
				slot.discard(true)
				return
			}
		}
		a.scheduleCleanup(slot, key)
	})
}

// Close releases all language-server processes owned by this adapter.
func (a *NavigationLSP) Close() {
	a.pool.mu.Lock()
	a.pool.closed = true
	slots := a.pool.slots
	a.pool.mu.Unlock()
	for _, slot := range slots {
		slot.gate <- struct{}{}
		slot.discard(true)
		slot.release()
	}
}
