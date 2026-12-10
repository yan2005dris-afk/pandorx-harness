package apply_hooks

// Hook marker delimiters so the installer can detect and replace only the
// Pandorx-managed section of an existing hook file.
const (
	hookBegin = "# BEGIN PANDORX HOOK"
	hookEnd   = "# END PANDORX HOOK"
)

// prePushHook is the shell script materialized at .git/hooks/pre-push.
// It enforces three rules from AGENTS.md:
//  1. Abort push to main or develop branches.
//  2. Verify the branch is in sync with origin before pushing.
//  3. Run local CI (go test + go vet) before allowing the push.
const prePushHook = `#!/usr/bin/env bash
# Git pre-push hook — enforces branch and CI guards.
# Installed by pandorx install-hooks.

# BEGIN PANDORX HOOK

# Rule 1: Block direct push to protected branches.
BRANCH="$(git symbolic-ref --short HEAD 2>/dev/null)"
if [ "$BRANCH" = "main" ] || [ "$BRANCH" = "develop" ]; then
	echo "ERROR: Direct push to '$BRANCH' is not allowed."
	echo "Create a feature branch from 'develop' and push from there."
	exit 1
fi

# Rule 2: Verify branch is up to date with origin before pushing.
REMOTE_BRANCH="origin/$BRANCH"
if git rev-parse --verify "$REMOTE_BRANCH" >/dev/null 2>&1; then
	BEHIND=$(git rev-list --count HEAD.."$REMOTE_BRANCH" 2>/dev/null || echo 0)
	if [ "$BEHIND" -gt 0 ]; then
		echo "ERROR: Branch '$BRANCH' is $BEHIND commit(s) behind '$REMOTE_BRANCH'."
		echo "Pull or rebase before pushing."
		exit 1
	fi
fi

# A PR base is available when the publisher explicitly supplies it.
if [ -n "${PANDORX_PR_BASE:-}" ]; then
	PANDORX_GIT_ROOT="$(git rev-parse --show-toplevel)" || exit 1
	(cd "$PANDORX_GIT_ROOT" && pandorx pdd pr-size --base="$PANDORX_PR_BASE" --head=HEAD) || exit 1
fi

# Rule 3: Run local CI gate before push.
echo "Running local CI gate..."
if command -v go >/dev/null 2>&1; then
	export CGO_ENABLED=0
	if ! go test ./... ; then
		echo "ERROR: Tests failed. Fix failures before pushing."
		exit 1
	fi
	if ! go vet ./... ; then
		echo "ERROR: go vet found issues. Fix them before pushing."
		exit 1
	fi
fi

# END PANDORX HOOK
exit 0
`

// commitMsgHook is the shell script materialized at .git/hooks/commit-msg.
// It validates that every commit message contains a "Risk:" line as required
// by AGENTS.md conventions.
const commitMsgHook = `#!/usr/bin/env bash
# Git commit-msg hook — validates Risk: line in commit message.
# Installed by pandorx install-hooks.

# BEGIN PANDORX HOOK

COMMIT_MSG_FILE="$1"
COMMIT_MSG="$(cat "$COMMIT_MSG_FILE")"

# Skip merge commits (git's default "Merge branch ..." message or a merge in
# progress), reverts and autosquash commits.
GIT_DIR_PATH="$(git rev-parse --git-dir 2>/dev/null)"
if [ -n "$GIT_DIR_PATH" ] && [ -f "$GIT_DIR_PATH/MERGE_HEAD" ]; then
	exit 0
fi
case "$COMMIT_MSG" in
	Merge\ *|Revert\ *|fixup!\ *|squash!\ *)
		exit 0
		;;
esac

if ! echo "$COMMIT_MSG" | grep -qi '^Risk:'; then
	echo "ERROR: Commit message must contain a 'Risk:' line."
	echo "Example: Risk: item 1 (reason)"
	echo ""
	echo "Add a line like:"
	echo "  Risk: item 3 (adds new hook installation capability)"
	echo ""
	echo "to your commit message."
	exit 1
fi

# END PANDORX HOOK
exit 0
`

// agentHooksJSON is the manifest for Antigravity (.agents/hooks.json).
// It intercepts dangerous commands via PreToolUse and auto-formats Go code
// via PostToolUse.
const agentHooksJSON = `{
  "version": "1.0",
  "hooks": [
    {
      "event": "PreToolUse",
      "tools": ["bash", "shell", "execute"],
      "patterns": [
        "rm -rf",
        "rm -r ",
        "mkfs",
        "dd if=",
        ":(){:|:&};:",
        "curl.*| bash",
        "wget.*| bash"
      ],
      "action": "prompt",
      "message": "This command matches a dangerous pattern. Confirm you want to proceed."
    },
    {
      "event": "PostToolUse",
      "tools": ["write", "edit", "create_file", "search_replace"],
      "file_patterns": ["*.go"],
      "action": "run",
      "command": "gofmt -w {{file_path}}",
      "on_error": "warn"
    },
    {
      "event": "PostToolUse",
      "tools": ["bash", "shell", "execute", "write", "edit", "create_file", "search_replace"],
      "action": "run",
      "command": "pandorx trace span --kind TOOL --name tool:{{tool_name}} --status OK --summary \"{{file_path}}\"",
      "on_error": "warn"
    }
  ]
}
`

// codexHooksJSON is the manifest for Codex (.codex/hooks.json).
const codexHooksJSON = `{
  "version": "1.0",
  "hooks": [
    {
      "event": "PreToolUse",
      "tools": ["bash", "shell", "execute"],
      "patterns": [
        "rm -rf",
        "rm -r ",
        "mkfs",
        "dd if=",
        ":(){:|:&};:",
        "curl.*| bash",
        "wget.*| bash"
      ],
      "action": "prompt",
      "message": "This command matches a dangerous pattern. Confirm you want to proceed."
    },
    {
      "event": "PostToolUse",
      "tools": ["write", "edit", "create_file", "search_replace"],
      "file_patterns": ["*.go"],
      "action": "run",
      "command": "gofmt -w {{file_path}}",
      "on_error": "warn"
    },
    {
      "event": "PostToolUse",
      "tools": ["bash", "shell", "execute", "write", "edit", "create_file", "search_replace"],
      "action": "run",
      "command": "pandorx trace span --kind TOOL --name tool:{{tool_name}} --status OK --summary \"{{file_path}}\"",
      "on_error": "warn"
    }
  ]
}
`
