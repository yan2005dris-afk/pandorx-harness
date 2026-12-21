// Package testfake materializes fake executables that run in every operating
// system the project supports: Linux, macOS and Windows.
//
// A fake is a copy of the running test binary with a specification file next
// to it. When the copy starts, it looks for the specification next to itself
// and impersonates the fake: it answers with the recorded output, checks the
// arguments it received, records what it was given and exits with the
// recorded status.
//
// The copy exists because a test cannot rely on a shell script. Windows has
// no shebang, and os/exec cannot launch a .cmd file either: CreateProcess
// only takes a real image. A copy of the test binary is a real executable in
// every system, so the same fake runs everywhere and the suite exercises the
// same code in Linux, macOS and Windows.
//
// A test package that materializes fakes calls ExitIfFake from an init
// function, so the copy knows it has to impersonate:
//
//	func init() { testfake.ExitIfFake() }
package testfake

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SpecSuffix names the file that holds the specification of a fake binary.
const SpecSuffix = ".fake.json"

// Spec describes what a fake executable does when it runs.
type Spec struct {
	// Stdout is written to the standard output of the fake.
	Stdout string `json:"stdout,omitempty"`
	// StdoutRepeat writes the standard output of the fake as many times as
	// this value says. It floods the output without a big specification.
	StdoutRepeat int `json:"stdout_repeat,omitempty"`
	// Stderr is written to the standard error of the fake.
	Stderr string `json:"stderr,omitempty"`
	// ExitCode is the status the fake exits with.
	ExitCode int `json:"exit_code,omitempty"`
	// SleepSeconds pauses the fake before it exits. It exercises the timeout
	// of the caller.
	SleepSeconds int `json:"sleep_seconds,omitempty"`
	// Expect maps the position of an argument, counted from one, to the value
	// it has to hold. The fake fails when an expectation does not hold.
	Expect map[int]string `json:"expect,omitempty"`
	// Mismatch is written to the standard error when an expectation fails.
	Mismatch string `json:"mismatch,omitempty"`
	// RecordArgsTo is the file that receives the arguments of the fake, one
	// per line.
	RecordArgsTo string `json:"record_args_to,omitempty"`
	// RecordEnvTo is the file that receives the environment of the fake, one
	// variable per line.
	RecordEnvTo string `json:"record_env_to,omitempty"`
	// StdoutEnvVars names the environment variables whose values are written
	// to the standard output, one per line. A variable that is not set writes
	// an empty line.
	StdoutEnvVars []string `json:"stdout_env_vars,omitempty"`
	// StdoutWorkingDir writes the working directory of the fake to the
	// standard output.
	StdoutWorkingDir bool `json:"stdout_working_dir,omitempty"`
	// HoldStdoutSeconds starts a descendant that inherits the output of the
	// fake and holds it open for this many seconds. The fake itself answers
	// and exits: the descendant keeps the pipe open after it, the way a
	// daemonized child of a real CLI does.
	HoldStdoutSeconds int `json:"hold_stdout_seconds,omitempty"`
	// RecordStdinTo is the file that receives the standard input of the fake.
	RecordStdinTo string `json:"record_stdin_to,omitempty"`
}

// HoldEnv names the environment variable that turns a fake into the
// descendant that holds the output pipe open.
const HoldEnv = "PANDORX_TESTFAKE_HOLD"

// T is the part of *testing.T that Install needs.
type T interface {
	Helper()
	Fatalf(format string, args ...any)
}

// Install materializes the fake executable named name inside dir and returns
// the path of the fake. The name receives the extension of the operating
// system, so the fake is found by PATH exactly like a real CLI.
//
// The caller reads the files the fake records from dir.
func Install(t T, dir, name string, spec Spec) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create the directory of the fake %q: %v", name, err)
	}
	bin := filepath.Join(dir, BinaryName(name))
	if err := copyExecutable(os.Args[0], bin); err != nil {
		t.Fatalf("materialize the fake %q: %v", bin, err)
	}
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("encode the specification of the fake %q: %v", bin, err)
	}
	if err := os.WriteFile(SpecPath(bin), data, 0o644); err != nil {
		t.Fatalf("write the specification of the fake %q: %v", bin, err)
	}
	return bin
}

// BinaryName returns the name a fake binary takes in the current operating
// system: Windows appends the extension of its executables, the other systems
// do not.
func BinaryName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// SpecPath returns the path of the specification that belongs to the fake
// binary at bin.
func SpecPath(bin string) string {
	return bin + SpecSuffix
}

// ExitIfFake makes the test binary impersonate a fake when it is started as
// one. It returns when the binary is not a fake, so it is safe to call it
// from an init function of a test package.
//
// The impersonation happens before the flags are parsed, because a fake is
// started with the arguments of the CLI it impersonates.
func ExitIfFake() {
	if hold := os.Getenv(HoldEnv); hold != "" {
		seconds, err := strconv.Atoi(hold)
		if err != nil {
			fmt.Fprintf(os.Stderr, "the descendant of the fake cannot read %q: %v\n", hold, err)
			os.Exit(2)
		}
		time.Sleep(time.Duration(seconds) * time.Second)
		os.Exit(0)
	}
	spec, ok := readSpec(os.Args[0])
	if !ok {
		return
	}
	os.Exit(run(spec, os.Args[1:]))
}

// readSpec reads the specification that sits next to the binary at path. It
// reports false when the binary is not a fake.
func readSpec(path string) (Spec, bool) {
	candidates := []string{path}
	if abs, err := filepath.Abs(path); err == nil {
		candidates = append(candidates, abs)
	}
	for _, candidate := range candidates {
		data, err := os.ReadFile(SpecPath(candidate))
		if err != nil {
			continue
		}
		var spec Spec
		if err := json.Unmarshal(data, &spec); err != nil {
			fmt.Fprintf(os.Stderr, "the fake %q holds an unreadable specification: %v\n", candidate, err)
			os.Exit(2)
		}
		return spec, true
	}
	return Spec{}, false
}

// run impersonates the fake described by spec and returns the status it
// exits with.
func run(spec Spec, args []string) int {
	if message, ok := checkArgs(spec, args); !ok {
		fmt.Fprintln(os.Stderr, message)
		return 1
	}
	if spec.RecordArgsTo != "" {
		if err := writeLines(spec.RecordArgsTo, args); err != nil {
			fmt.Fprintf(os.Stderr, "the fake could not record its arguments: %v\n", err)
			return 1
		}
	}
	if spec.RecordEnvTo != "" {
		if err := writeLines(spec.RecordEnvTo, os.Environ()); err != nil {
			fmt.Fprintf(os.Stderr, "the fake could not record its environment: %v\n", err)
			return 1
		}
	}
	if spec.RecordStdinTo != "" {
		stdinBytes, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "the fake could not read its standard input: %v\n", err)
			return 1
		}
		if err := os.WriteFile(spec.RecordStdinTo, stdinBytes, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "the fake could not record its standard input: %v\n", err)
			return 1
		}
	}
	if spec.SleepSeconds > 0 {
		time.Sleep(time.Duration(spec.SleepSeconds) * time.Second)
	}
	if spec.HoldStdoutSeconds > 0 {
		holdStdout(spec.HoldStdoutSeconds)
	}
	if spec.StdoutWorkingDir {
		dir, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "the fake could not read its working directory: %v\n", err)
			return 1
		}
		fmt.Fprintln(os.Stdout, dir)
	}
	for _, name := range spec.StdoutEnvVars {
		fmt.Fprintln(os.Stdout, os.Getenv(name))
	}
	if spec.StdoutRepeat > 0 {
		if err := writeRepeated(os.Stdout, spec.Stdout, spec.StdoutRepeat); err != nil {
			fmt.Fprintf(os.Stderr, "the fake could not write its output: %v\n", err)
			return 1
		}
	} else if spec.Stdout != "" {
		fmt.Fprint(os.Stdout, spec.Stdout)
	}
	if spec.Stderr != "" {
		fmt.Fprint(os.Stderr, spec.Stderr)
	}
	return spec.ExitCode
}

// blockSize is the size of the block a flood of output is written with.
const blockSize = 64 * 1024

// writeRepeated writes the text as many times as the specification says.
//
// The text is written in blocks: one write per repetition turns a flood of
// eight million bytes into eight million writes, and the probe that reads the
// flood gives up before the flood ends.
func writeRepeated(w io.Writer, text string, times int) error {
	if text == "" || times <= 0 {
		return nil
	}

	repeats := blockSize / len(text)
	if repeats < 1 {
		repeats = 1
	}
	block := strings.Repeat(text, repeats)

	for times > 0 {
		count := repeats
		if times < count {
			count = times
		}
		if _, err := io.WriteString(w, block[:len(text)*count]); err != nil {
			return err
		}
		times -= count
	}
	return nil
}

// checkArgs verifies the expectations of the spec against the arguments the
// fake received. It returns the message of the failure when one does not
// hold.
func checkArgs(spec Spec, args []string) (string, bool) {
	if len(spec.Expect) == 0 {
		return "", true
	}
	positions := make([]int, 0, len(spec.Expect))
	for position := range spec.Expect {
		positions = append(positions, position)
	}
	sort.Ints(positions)
	for _, position := range positions {
		want := spec.Expect[position]
		got := ""
		if position >= 1 && position-1 < len(args) {
			got = args[position-1]
		}
		if got == want {
			continue
		}
		message := spec.Mismatch
		if message == "" {
			message = fmt.Sprintf("the argument %d is %q, want %q", position, got, want)
		}
		return fmt.Sprintf("%s: got %q", message, got), false
	}
	return "", true
}

// holdStdout starts a descendant that inherits the output of the fake and
// keeps it open for the given seconds. The descendant is not waited for: the
// fake answers and exits, and the pipe stays open because of the descendant.
func holdStdout(seconds int) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), HoldEnv+"="+strconv.Itoa(seconds))
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "the fake could not start the descendant that holds the output: %v\n", err)
	}
}

// writeLines writes the given lines to the file at path, one per line.
func writeLines(path string, lines []string) error {
	body := ""
	for _, line := range lines {
		body += line + "\n"
	}
	return os.WriteFile(path, []byte(body), 0o644)
}

// copyExecutable copies the file at src to dst and leaves it executable.
func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
