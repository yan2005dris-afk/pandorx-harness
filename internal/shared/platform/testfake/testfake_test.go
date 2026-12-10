package testfake

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The fakes of this package are copies of this test binary: the copy finds
// its specification next to itself and impersonates the fake.
func init() {
	ExitIfFake()
}

func TestInstallMaterializesAReadableFake(t *testing.T) {
	dir := t.TempDir()
	bin := Install(t, dir, "fake-cli", Spec{Stdout: "the answer\n"})

	if filepath.Base(bin) != BinaryName("fake-cli") {
		t.Errorf("the fake is named %q, want %q", filepath.Base(bin), BinaryName("fake-cli"))
	}
	if _, err := os.Stat(SpecPath(bin)); err != nil {
		t.Errorf("the fake has no specification next to it: %v", err)
	}
}

func TestTheFakeAnswersWithItsSpecification(t *testing.T) {
	dir := t.TempDir()
	bin := Install(t, dir, "fake-cli", Spec{Stdout: "the answer\n"})

	out, err := exec.Command(bin).Output()
	if err != nil {
		t.Fatalf("run the fake: %v", err)
	}
	if string(out) != "the answer\n" {
		t.Errorf("stdout = %q, want %q", string(out), "the answer\n")
	}
}

func TestTheFakeExitsWithItsStatus(t *testing.T) {
	dir := t.TempDir()
	bin := Install(t, dir, "fake-cli", Spec{Stderr: "fatal: the command failed\n", ExitCode: 2})

	cmd := exec.Command(bin)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatal("the fake exited with 0, want a failure")
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("run the fake: %v", err)
	}
	if exitErr.ExitCode() != 2 {
		t.Errorf("exit code = %d, want 2", exitErr.ExitCode())
	}
	if !strings.Contains(stderr.String(), "fatal: the command failed") {
		t.Errorf("stderr = %q, want the recorded message", stderr.String())
	}
}

func TestTheFakeRefusesArgumentsThatBreakItsExpectation(t *testing.T) {
	dir := t.TempDir()
	bin := Install(t, dir, "fake-cli", Spec{
		Stdout:   "the answer\n",
		Expect:   map[int]string{1: "exec"},
		Mismatch: "invalid subcommand",
	})

	t.Run("the arguments that hold the expectation are accepted", func(t *testing.T) {
		out, err := exec.Command(bin, "exec").Output()
		if err != nil {
			t.Fatalf("run the fake: %v", err)
		}
		if string(out) != "the answer\n" {
			t.Errorf("stdout = %q, want %q", string(out), "the answer\n")
		}
	})

	t.Run("the arguments that break the expectation are refused", func(t *testing.T) {
		cmd := exec.Command(bin, "run")
		var stderr strings.Builder
		cmd.Stderr = &stderr
		err := cmd.Run()
		if err == nil {
			t.Fatal("the fake accepted the arguments, want a failure")
		}
		if !strings.Contains(stderr.String(), "invalid subcommand") {
			t.Errorf("stderr = %q, want the recorded mismatch", stderr.String())
		}
	})
}

func TestTheFakeRecordsItsArgumentsAndItsEnvironment(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	envFile := filepath.Join(dir, "env.txt")
	bin := Install(t, dir, "fake-cli", Spec{
		RecordArgsTo: argsFile,
		RecordEnvTo:  envFile,
	})

	t.Setenv("PANDORX_TESTFAKE_MARKER", "present")
	if err := exec.Command(bin, "run", "--standalone", "ping").Run(); err != nil {
		t.Fatalf("run the fake: %v", err)
	}

	args := readFile(t, argsFile)
	if args != "run\n--standalone\nping\n" {
		t.Errorf("the recorded arguments are %q, want one argument per line", args)
	}
	if !strings.Contains(readFile(t, envFile), "PANDORX_TESTFAKE_MARKER=present") {
		t.Error("the recorded environment does not hold the marker")
	}
}

func TestTheFakeAnswersWithTheEnvironmentItReceived(t *testing.T) {
	dir := t.TempDir()
	bin := Install(t, dir, "fake-cli", Spec{StdoutEnvVars: []string{"PANDORX_TESTFAKE_MARKER"}})

	t.Setenv("PANDORX_TESTFAKE_MARKER", "present")
	out, err := exec.Command(bin).Output()
	if err != nil {
		t.Fatalf("run the fake: %v", err)
	}
	if string(out) != "present\n" {
		t.Errorf("stdout = %q, want %q", string(out), "present\n")
	}
}

func TestTheFakeAnswersWithItsWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	bin := Install(t, dir, "fake-cli", Spec{StdoutWorkingDir: true})

	cmd := exec.Command(bin)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("run the fake: %v", err)
	}
	got := strings.TrimSpace(string(out))
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		want = dir
	}
	if got != want {
		t.Errorf("the working directory is %q, want %q", got, want)
	}
}

func TestBinaryNameFollowsTheOperatingSystem(t *testing.T) {
	got := BinaryName("pandorx")
	if runtime.GOOS == "windows" {
		if got != "pandorx.exe" {
			t.Errorf("BinaryName = %q, want pandorx.exe", got)
		}
		return
	}
	if got != "pandorx" {
		t.Errorf("BinaryName = %q, want pandorx", got)
	}
}

func TestSpecPathSitsNextToTheBinary(t *testing.T) {
	bin := filepath.Join("dir", "fake-cli")
	want := bin + ".fake.json"
	if got := SpecPath(bin); got != want {
		t.Errorf("SpecPath = %q, want %q", got, want)
	}
}

// TestTheFloodIsWrittenInBlocks proves that a flood of output is written in
// blocks and not with a write per repetition: eight million writes take
// longer than the deadline of the probe that reads the flood.
func TestTheFloodIsWrittenInBlocks(t *testing.T) {
	counter := &countingWriter{}
	const size = 8 * 1024 * 1024

	if err := writeRepeated(counter, "A", size); err != nil {
		t.Fatalf("writeRepeated: %v", err)
	}

	if counter.written != size {
		t.Errorf("the flood wrote %d bytes, want %d", counter.written, size)
	}
	if counter.calls > 256 {
		t.Errorf("the flood took %d writes, want a handful of blocks", counter.calls)
	}
}

// TestTheFloodWritesTheTextRepeated proves that the flood holds exactly the
// text the specification says, as many times as it says.
func TestTheFloodWritesTheTextRepeated(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		times int
		want  string
	}{
		{name: "a text repeated three times", text: "ab", times: 3, want: "ababab"},
		{name: "a single repetition", text: "ab", times: 1, want: "ab"},
		{name: "no repetition writes nothing", text: "ab", times: 0, want: ""},
		{name: "an empty text writes nothing", text: "", times: 3, want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf strings.Builder
			if err := writeRepeated(&buf, tc.text, tc.times); err != nil {
				t.Fatalf("writeRepeated: %v", err)
			}
			if buf.String() != tc.want {
				t.Errorf("the flood wrote %q, want %q", buf.String(), tc.want)
			}
		})
	}
}

// countingWriter counts the bytes and the calls of a writer.
type countingWriter struct {
	written int
	calls   int
}

func (c *countingWriter) Write(p []byte) (int, error) {
	c.written += len(p)
	c.calls++
	return len(p), nil
}

func TestCheckArgsReportsTheFirstExpectationThatDoesNotHold(t *testing.T) {
	spec := Spec{
		Expect:   map[int]string{1: "exec", 4: "resume"},
		Mismatch: "expected resume args",
	}

	t.Run("the expectations that hold pass", func(t *testing.T) {
		message, ok := checkArgs(spec, []string{"exec", "--model", "m", "resume", "sess-1"})
		if !ok {
			t.Errorf("checkArgs refused the arguments: %s", message)
		}
	})

	t.Run("a broken expectation is reported", func(t *testing.T) {
		message, ok := checkArgs(spec, []string{"exec", "--model", "m", "run", "sess-1"})
		if ok {
			t.Fatal("checkArgs accepted the arguments, want a failure")
		}
		if !strings.Contains(message, "expected resume args") {
			t.Errorf("message = %q, want the recorded mismatch", message)
		}
	})

	t.Run("a missing argument is reported", func(t *testing.T) {
		message, ok := checkArgs(spec, []string{"exec"})
		if ok {
			t.Fatal("checkArgs accepted the arguments, want a failure")
		}
		if !strings.Contains(message, "expected resume args") {
			t.Errorf("message = %q, want the recorded mismatch", message)
		}
	})
}

// readFile reads the file at path and fails the test when it cannot.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}
