package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/yan2005dris-afk/pandorx/internal/provider"
	"github.com/yan2005dris-afk/pandorx/internal/provider/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/provider/textutil"
)

var _ provider.StreamingProvider = (*Provider)(nil)

// CompleteStream runs `claude --print --output-format stream-json` and hands
// every text delta to onDelta while the CLI is still writing. The final
// response is projected exactly like Complete's. When the CLI does not speak
// stream-json, or the output cannot be parsed, it degrades to Complete.
func (p *Provider) CompleteStream(ctx context.Context, req provider.ProviderRequest, onDelta func(string) error) (provider.ProviderResponse, error) {
	if onDelta == nil {
		return p.Complete(ctx, req)
	}
	bin, err := p.resolveBinary()
	if err != nil {
		return provider.ProviderResponse{}, err
	}

	prompt := req.Prompt
	if req.Lens != "" {
		prompt = textutil.WrapLensPrompt(req.Lens, prompt)
	}
	materialized, err := materializeCapabilities(req.WorkspaceDir, req.CapabilityRecords)
	if err != nil {
		return provider.ProviderResponse{}, err
	}

	sessionID := req.SessionID
	resumed := sessionID != ""
	if !resumed {
		sessionID, err = newSessionID()
		if err != nil {
			return provider.ProviderResponse{}, err
		}
	}

	// --verbose is required by the CLI for stream-json in print mode;
	// --include-partial-messages turns whole messages into deltas.
	args := []string{"--print", "--output-format", "stream-json", "--verbose", "--include-partial-messages", "--model", req.Model}
	args = append(args, materialized.Args...)
	if resumed {
		args = append(args, "--resume", sessionID)
	} else {
		args = append(args, "--session-id", sessionID)
	}

	// The parser cancels the run when the consumer rejects a delta.
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream := newStreamParser(onDelta, cancel)

	res, runErr := cliexec.Run(runCtx, cliexec.Spec{
		Bin:        bin,
		Args:       args,
		Stdin:      prompt,
		Env:        p.ExtraEnv,
		Dir:        req.WorkspaceDir,
		Timeout:    p.Timeout,
		LiveWriter: stream,
	})
	stream.Finish()
	if deltaErr := stream.DeltaError(); deltaErr != nil {
		return provider.ProviderResponse{}, deltaErr
	}
	if runErr != nil {
		if ctx.Err() != nil {
			return provider.ProviderResponse{}, ctx.Err()
		}
		if streamUnsupported(runErr) {
			// The CLI rejected the streaming flags themselves: answer the
			// normal way instead of failing the turn.
			return p.Complete(ctx, req)
		}
		return provider.ProviderResponse{}, p.executionError(runErr, sessionID, req)
	}

	metrics, ok := stream.Result()
	if !ok {
		// The CLI ran but did not speak the protocol the parser knows:
		// degrade to the batch invocation instead of dropping the answer.
		return p.Complete(ctx, req)
	}
	return projectResult(req, sessionID, resumed, res.Duration.Milliseconds(), metrics), nil
}

// streamUnsupported reports whether the CLI rejected the streaming flags
// themselves, which is the one failure the batch invocation can avoid.
func streamUnsupported(err error) bool {
	var runErr *cliexec.RunError
	if !errors.As(err, &runErr) {
		return false
	}
	text := strings.ToLower(runErr.Stdout + "\n" + runErr.Stderr)
	for _, marker := range []string{"unknown option", "unrecognized option", "unknown argument", "unexpected argument"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

// streamLine is one NDJSON line of the CLI output: a partial message event
// carries text deltas and the result line carries the batch envelope.
type streamLine struct {
	Type  string `json:"type"`
	Event struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	} `json:"event"`
	resultMetrics
}

// streamParser is the io.Writer the CLI output is teed into: it splits the
// byte stream into lines and keeps the deltas and result metrics.
type streamParser struct {
	onDelta func(string) error
	cancel  context.CancelFunc
	pending bytes.Buffer

	mu       sync.Mutex
	metrics  *resultMetrics
	deltaErr error
}

func newStreamParser(onDelta func(string) error, cancel context.CancelFunc) *streamParser {
	return &streamParser{onDelta: onDelta, cancel: cancel}
}

// Write consumes what the CLI wrote and never fails the pipe: a rejected
// delta is remembered and the run cancelled, so the failure surfaces once.
func (s *streamParser) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.pending.Write(p)
	for {
		index := bytes.IndexByte(s.pending.Bytes(), '\n')
		if index < 0 {
			break
		}
		s.consume(string(s.pending.Next(index + 1)))
	}
	return len(p), nil
}

// Finish consumes the last line when the CLI did not terminate it with a
// newline.
func (s *streamParser) Finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending.Len() == 0 {
		return
	}
	line := s.pending.String()
	s.pending.Reset()
	s.consume(line)
}

// consume parses one line. Lines that are not JSON are diagnostics the CLI
// wrote to stderr: they are not deltas, and the run's error carries them.
func (s *streamParser) consume(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	var event streamLine
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		return
	}
	switch event.Type {
	case "stream_event":
		if event.Event.Type == "content_block_delta" && event.Event.Delta.Type == "text_delta" {
			s.emit(event.Event.Delta.Text)
		}
	case "result":
		if event.Result != nil {
			metrics := event.resultMetrics
			s.metrics = &metrics
		}
	}
}

// emit forwards one delta unless the consumer already failed.
func (s *streamParser) emit(text string) {
	if text == "" || s.deltaErr != nil {
		return
	}
	if err := s.onDelta(text); err != nil {
		s.deltaErr = err
		if s.cancel != nil {
			s.cancel()
		}
	}
}

// Result returns the metrics of the result event, when the CLI emitted one.
func (s *streamParser) Result() (resultMetrics, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.metrics == nil {
		return resultMetrics{}, false
	}
	return *s.metrics, true
}

// DeltaError returns the first error the consumer returned.
func (s *streamParser) DeltaError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deltaErr
}
