package verifier

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
)

// DockerSandboxRunner implements verifier.SandboxRunner by executing commands
// inside an ephemeral Docker container with Node.js LTS and dependencies.
type DockerSandboxRunner struct {
	ImageName string
}

// NewDockerSandboxRunner creates a runner with the default or specified container image.
func NewDockerSandboxRunner(image string) *DockerSandboxRunner {
	if image == "" {
		image = "node:20-alpine"
	}
	return &DockerSandboxRunner{ImageName: image}
}

// RunCommand mounts the target directory into /workspace inside the container
// and runs the given command.
func (d *DockerSandboxRunner) RunCommand(ctx context.Context, dir string, cmd string, args ...string) (string, string, int, error) {
	dockerArgs := []string{
		"run", "--rm",
		"-v", fmt.Sprintf("%s:/workspace", dir),
		"-w", "/workspace",
		d.ImageName,
		cmd,
	}
	dockerArgs = append(dockerArgs, args...)

	execCmd := exec.CommandContext(ctx, "docker", dockerArgs...)

	var stdout, stderr bytes.Buffer
	execCmd.Stdout = &stdout
	execCmd.Stderr = &stderr

	err := execCmd.Run()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
		}
	}

	return stdout.String(), stderr.String(), exitCode, err
}
