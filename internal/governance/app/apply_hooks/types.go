package apply_hooks

import "fmt"

// Options controls which hooks the Service installs.
type Options struct {
	// Workspace is the root of the project workspace.
	Workspace string
	// InstallGit installs .git/hooks/pre-push and .git/hooks/commit-msg.
	InstallGit bool
	// InstallAgents installs .agents/hooks.json and .codex/hooks.json.
	InstallAgents bool
	// Force overwrites existing Pandorx hooks without checking markers.
	Force bool
}

// Result summarizes what the install operation did.
type Result struct {
	GitHooksInstalled   bool
	AgentHooksInstalled bool
	Warnings            []string
}

func (r *Result) AddWarning(msg string) {
	r.Warnings = append(r.Warnings, msg)
}

// Validate checks that the options are sufficient to do something.
func (o Options) Validate() error {
	if o.Workspace == "" {
		return fmt.Errorf("apply_hooks: workspace is required")
	}
	if !o.InstallGit && !o.InstallAgents {
		return fmt.Errorf("apply_hooks: at least one of --git or --agents must be set")
	}
	return nil
}
