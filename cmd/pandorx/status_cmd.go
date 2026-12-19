package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/cobra"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// newStatusCmd returns `pandorx status [<id>]`: the project overview without an
// id, or one view of a job or lineage (job, lineage, review, heartbeat).
func newStatusCmd() *cobra.Command {
	var jsonOut, watch, followCheckpoints bool
	var afterCursor int64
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
			if followCheckpoints && !watch {
				return fmt.Errorf("status: --follow-checkpoints requires --watch")
			}
			if cmd.Flags().Changed("after") && !followCheckpoints {
				return fmt.Errorf("status: --after requires --follow-checkpoints")
			}
			if afterCursor < 0 {
				return fmt.Errorf("status: --after cursor must not be negative")
			}
			if watch && len(args) == 0 {
				return fmt.Errorf("status: --watch needs a job or lineage id")
			}
			if followCheckpoints && orchdelegation.StatusSourceOf(args[0]) != "job" {
				return fmt.Errorf("status: --follow-checkpoints requires a job id (job-…)")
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
				if followCheckpoints {
					return runStatusFollowCheckpoints(cmd, workspaceFlag, args[0], jsonOut, afterCursor)
				}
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
	cmd.Flags().BoolVar(&followCheckpoints, "follow-checkpoints", false, "with --watch, follow durable job transitions through human checkpoints")
	cmd.Flags().Int64Var(&afterCursor, "after", 0, "with --follow-checkpoints, resume after this exclusive global event cursor")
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
	if s.ExecutionTimeoutMS != nil {
		fmt.Fprintf(&b, "  timeout de ejecución: %s\n", formatExecutionTimeout(*s.ExecutionTimeoutMS))
	}
	if s.ExecutionDeadline != nil {
		fmt.Fprintf(&b, "  deadline del intento: %s\n", s.ExecutionDeadline.Local().Format("2006-01-02 15:04:05"))
	}
	if s.ExecutionBudget != nil {
		fmt.Fprintf(&b, "  ejecución: %s\n", s.ExecutionBudget.Text())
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
	if s.CancelReason != "" {
		fmt.Fprintf(&b, "  motivo de cancelación: %s\n", s.CancelReason)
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

func runStatusFollowCheckpoints(cmd *cobra.Command, workspaceFlag, id string, jsonOut bool, afterCursor int64) error {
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
	logDir := cfg.JobLogDir
	if logDir == "" {
		logDir = delegate_jobs.JobLogDir()
	}
	wake, closeWatcher := statusWatchWakeups(ctx, workspace, logDir)
	defer closeWatcher()
	load := func(ctx context.Context) (orchdelegation.TaskStatusOutput, error) {
		return orchdelegation.TaskStatus(ctx, cfg, "job", id)
	}
	list := func(ctx context.Context, jobID string, after int64, limit int) ([]project.DelegateJobEvent, error) {
		return listDurableJobEvents(ctx, workspace, jobID, after, limit)
	}
	out := cmd.OutOrStdout()
	enc := json.NewEncoder(out)
	emit := func(event statusCheckpointEvent) error {
		if jsonOut {
			return enc.Encode(event)
		}
		_, err := fmt.Fprintln(out, renderStatusCheckpointEvent(event))
		return err
	}
	_, err = followJobCheckpoints(ctx, id, afterCursor, load, list, wake, 30*time.Second, emit)
	return err
}

func renderStatusCheckpointEvent(event statusCheckpointEvent) string {
	line := fmt.Sprintf("%s  #%d %s", event.JobID, event.Cursor, event.State)
	if event.FromState != "" {
		line = fmt.Sprintf("%s  #%d %s -> %s", event.JobID, event.Cursor, event.FromState, event.State)
	}
	line += fmt.Sprintf(" actor=%s cause=%s", event.Actor, event.CauseCode)
	if event.Question != "" {
		line += "\n  pregunta pendiente: " + event.Question
	}
	return line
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
