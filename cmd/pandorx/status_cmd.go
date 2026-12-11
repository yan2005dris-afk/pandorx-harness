package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/fsnotify/fsnotify"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// newStatusCmd returns `pandorx status [<id>]`: the project overview without an
// id, or one view of a job or lineage (job, lineage, review, heartbeat).
func newStatusCmd() *cobra.Command {
	var jsonOut, watch bool
	var timeout time.Duration
	var workspaceFlag string
	cmd := &cobra.Command{
		Use:   "status [<job_id|lineage_id>]",
		Short: "Show the project, or one job or lineage with its activity, heartbeat and review",
		Long: "Without an id, shows the project overview: active jobs, roles and work items.\n" +
			"With a job id (job-…) or a lineage id, shows in one view the state, phase, role,\n" +
			"provider and model, the last activity and how fresh it is, the worker heartbeat\n" +
			"and the review verdict.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			if watch && len(args) == 0 {
				return fmt.Errorf("status: --watch needs a job or lineage id")
			}
			if len(args) == 0 {
				workspace := strings.TrimSpace(workspaceFlag)
				if workspace == "" {
					var err error
					if workspace, err = os.Getwd(); err != nil {
						return fmt.Errorf("resolve workspace: %w", err)
					}
				}
				result, err := collectProjectStatus(ctx, workspace, time.Now())
				if err != nil {
					return err
				}
				if jsonOut {
					enc := json.NewEncoder(cmd.OutOrStdout())
					enc.SetIndent("", "  ")
					return enc.Encode(result)
				}
				return renderProjectStatus(cmd, result)
			}
			if watch {
				if timeout > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, timeout)
					defer cancel()
				}
				cmd.SetContext(ctx)
				return runStatusWatch(cmd, workspaceFlag, args[0], jsonOut)
			}
			status, err := loadTaskStatus(cmd, workspaceFlag, args[0])
			if err != nil {
				return err
			}
			if jsonOut {
				return writeJSON(cmd, status)
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), renderTaskStatus(status, time.Now()))
			return err
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "emit JSON (with --watch: one NDJSON event per change)")
	cmd.Flags().BoolVar(&watch, "watch", false, "follow the job live until it reaches a terminal state")
	cmd.Flags().DurationVar(&timeout, "timeout", 0, "with --watch, stop after this long (e.g. 30m)")
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	return cmd
}

// loadTaskStatus reads one job or lineage through the projection the MCP
// task_status tool uses.
func loadTaskStatus(cmd *cobra.Command, workspaceFlag, id string) (orchdelegation.TaskStatusOutput, error) {
	workspace, err := resolveJobWorkspace(workspaceFlag)
	if err != nil {
		return orchdelegation.TaskStatusOutput{}, err
	}
	cfg, closeSink, err := commandDelegationConfig(cmd, workspace, "pandorx status")
	if err != nil {
		return orchdelegation.TaskStatusOutput{}, err
	}
	defer closeSink()
	id = strings.TrimSpace(id)
	return orchdelegation.TaskStatus(cmd.Context(), cfg, orchdelegation.StatusSourceOf(id), id)
}

// renderTaskStatus is the human view of one job or lineage.
func renderTaskStatus(s orchdelegation.TaskStatusOutput, now time.Time) string {
	var b strings.Builder
	id := s.JobID
	if id == "" {
		id = s.LineageID
	}
	fmt.Fprintf(&b, "%s  %s", id, s.Status)
	if s.Role != "" || s.Provider != "" {
		runtime := s.Provider + "/" + s.Model
		if s.Model == "" || strings.HasPrefix(s.Model, s.Provider+"/") {
			runtime = strings.TrimSuffix(s.Model, "/") // the model already names its provider
			if runtime == "" {
				runtime = s.Provider
			}
		}
		fmt.Fprintf(&b, "  (%s · %s)", s.Role, runtime)
	}
	b.WriteString("\n")
	if s.Title != "" {
		fmt.Fprintf(&b, "  tarea: %s\n", firstStatusLine(s.Title))
	}
	if s.ProgressPhase != "" {
		fmt.Fprintf(&b, "  fase: %s\n", s.ProgressPhase)
	}
	if hb := s.Heartbeat; hb != nil {
		if hb.Alive {
			fmt.Fprintf(&b, "  latido: vivo (lease hasta %s)\n", hb.LeaseExpiresAt.Local().Format("15:04:05"))
		} else {
			fmt.Fprintf(&b, "  latido: sin latido desde %s (¿worker caído?)\n", hb.LeaseExpiresAt.Local().Format("15:04:05"))
		}
	}
	if s.LastActivity != "" {
		age := ""
		if s.LastActivityAt != nil {
			age = " (hace " + now.Sub(*s.LastActivityAt).Round(time.Second).String() + ")"
		}
		fmt.Fprintf(&b, "  última actividad%s: %s\n", age, s.LastActivity)
	}
	if s.CurrentStep != nil {
		fmt.Fprintf(&b, "  paso en curso: %s %s\n", s.CurrentStep.Kind, s.CurrentStep.Lens)
	}
	if s.LineageID != "" && s.JobID != "" {
		fmt.Fprintf(&b, "  linaje: %s (%d pasos)\n", s.LineageID, len(s.Steps))
	}
	if s.Review != "" {
		fmt.Fprintf(&b, "  revisión: %s\n", s.Review)
	}
	if s.Question != "" {
		fmt.Fprintf(&b, "  pregunta pendiente: %s\n", s.Question)
	}
	if s.ResultCode != "" {
		fmt.Fprintf(&b, "  código: %s\n", s.ResultCode)
	}
	return b.String()
}

func firstStatusLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100]) + "…"
	}
	return s
}

// runStatusWatch follows one job or lineage live. It wakes when the job log or
// the project database is written, never on a fixed fast poll.
func runStatusWatch(cmd *cobra.Command, workspaceFlag, id string, jsonOut bool) error {
	ctx := cmd.Context()
	workspace, err := resolveJobWorkspace(workspaceFlag)
	if err != nil {
		return err
	}
	cfg, closeSink, err := commandDelegationConfig(cmd, workspace, "pandorx status")
	if err != nil {
		return err
	}
	defer closeSink()
	id = strings.TrimSpace(id)
	source := orchdelegation.StatusSourceOf(id)

	logDir := cfg.JobLogDir
	if logDir == "" {
		logDir = delegate_jobs.JobLogDir()
	}
	wake, closeWatcher := statusWatchWakeups(ctx, workspace, logDir)
	defer closeWatcher()

	out := cmd.OutOrStdout()
	enc := json.NewEncoder(out)
	emit := func(ev statusEvent) {
		if jsonOut {
			_ = enc.Encode(ev)
			return
		}
		line := fmt.Sprintf("%s  %s", ev.Time.Local().Format("15:04:05"), ev.State)
		if ev.Phase != "" && ev.Phase != ev.State {
			line += " · " + ev.Phase
		}
		if ev.HeartbeatAlive != nil && !*ev.HeartbeatAlive {
			line += " · sin latido"
		}
		if ev.Activity != "" {
			line += "  " + ev.Activity
		}
		if ev.Review != "" {
			line += "  revisión: " + ev.Review
		}
		_, _ = fmt.Fprintln(out, line)
	}
	load := func(ctx context.Context) (orchdelegation.TaskStatusOutput, error) {
		return orchdelegation.TaskStatus(ctx, cfg, source, id)
	}
	_, err = watchTaskStatus(ctx, load, wake, 30*time.Second, emit)
	return err
}

var newStatusWatchFSWatcher = fsnotify.NewWatcher

func statusWatchWakeups(ctx context.Context, workspace, logDir string) (<-chan struct{}, func()) {
	wake := make(chan struct{}, 1)
	watcher, err := newStatusWatchFSWatcher()
	if err != nil {
		return wake, func() {}
	}
	_ = os.MkdirAll(logDir, 0o755)
	_ = watcher.Add(logDir)
	_ = watcher.Add(filepath.Dir(workerDBPath(workspace)))
	go func() {
		// Writers are seen mid-transaction: events are settled for a
		// moment so the reload reads the committed state. -shm changes
		// on every read (ours too) and is ignored.
		var settle <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-settle:
				settle = nil
				select {
				case wake <- struct{}{}:
				default: // a wake-up is already pending
				}
			case event, ok := <-watcher.Events:
				if !ok {
					return
				}
				if strings.HasSuffix(event.Name, "-shm") {
					continue
				}
				settle = time.After(200 * time.Millisecond)
			case _, ok := <-watcher.Errors:
				if !ok {
					return
				}
			}
		}
	}()
	return wake, func() { _ = watcher.Close() }
}
