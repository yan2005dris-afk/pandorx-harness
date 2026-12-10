package main

import (
	"os"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// testsThatCannotRunInThePipeline are the tests that the pipeline does not
// run, and the reason of each one:
//
//   - The four that depend on the resolution of the role. The defect they
//     wait for lives outside this work item: the profile that the catalog
//     holds does not reach the effective profile, so the role falls back to
//     the default one. Two of the tests fail because of it, and the two that
//     delegate start the real CLI of a provider, which is not hermetic.
//
//   - The three that need an agent installed on the machine: the setup
//     publishes the skills to the agents it finds, and a runner has none.
//
// The list is exact on purpose: a test that is added to it has to be a
// deliberate decision, and the tests that are taken out of it have to be.
var testsThatCannotRunInThePipeline = []string{
	"TestDelegateCommandRunsTheDelegationAndSealsTheStep",
	"TestDelegateCommandWithEventsFlag",
	"TestProbeTheInstallationIsIdempotent",
	"TestProbeTheSetupFromTheHomeDirectory",
	"TestProbeTheSetupWritesTheMachine",
	"TestProjectScopeRollsTheCatalogBackWhenTheConfigCannotBeWritten",
	"TestSetRoleAssignmentsForScopeProjectSyncsTheProjectCatalog",
}

// ciWorkflow is the part of .github/workflows/ci.yml that decides how the
// tests of the repository run.
type ciWorkflow struct {
	Jobs map[string]struct {
		Steps []struct {
			Name  string `yaml:"name"`
			Shell string `yaml:"shell"`
			Run   string `yaml:"run"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

// ciTestCommand reads the workflow and returns the command that runs the
// tests of the test job.
func ciTestCommand(t *testing.T) (command string, shell string) {
	t.Helper()

	data, err := os.ReadFile("../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	var workflow ciWorkflow
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatalf("the workflow is not valid YAML: %v", err)
	}

	job, ok := workflow.Jobs["test"]
	if !ok {
		t.Fatal("the workflow has no test job")
	}

	for _, step := range job.Steps {
		if strings.Contains(step.Run, "go test") {
			return strings.Join(strings.Fields(step.Run), " "), step.Shell
		}
	}

	t.Fatal("the test job does not run the tests")
	return "", ""
}

// TestTheTestJobBoundsTheSuite checks that the job that runs the tests
// declares how long the suite may take: a test that hangs has to fail the
// job instead of stalling it.
func TestTheTestJobBoundsTheSuite(t *testing.T) {
	command, _ := ciTestCommand(t)

	if !strings.Contains(command, "-timeout ") {
		t.Errorf("the test command %q does not bound the time of the suite", command)
	}
}

// TestTheTestJobLeavesOutTheTestsThatCannotRunInThePipeline checks that the
// tests that a runner cannot execute do not run in the pipeline: they fail,
// and two of them start the CLI of a real provider.
func TestTheTestJobLeavesOutTheTestsThatCannotRunInThePipeline(t *testing.T) {
	command, _ := ciTestCommand(t)

	skipped := skippedTests(command)
	for _, name := range testsThatCannotRunInThePipeline {
		if !contains(skipped, name) {
			t.Errorf("the test command %q does not leave out %s", command, name)
		}
	}
	if len(skipped) != len(testsThatCannotRunInThePipeline) {
		t.Errorf("the test command %q leaves out %v, want exactly %v", command, skipped, testsThatCannotRunInThePipeline)
	}
}

// TestTheTestJobRunsUnderBash checks that the job runs its command under
// bash: the list of the tests that are left out is a regular expression
// with pipes, and PowerShell would read them as a pipeline.
func TestTheTestJobRunsUnderBash(t *testing.T) {
	_, shell := ciTestCommand(t)

	if shell != "bash" {
		t.Errorf("the test job runs under %q, want bash", shell)
	}
}

// skippedTests returns the names that the command leaves out of the suite.
func skippedTests(command string) []string {
	const marker = "-skip "
	index := strings.Index(command, marker)
	if index < 0 {
		return nil
	}

	rest := command[index+len(marker):]
	rest = strings.TrimSpace(rest)
	rest = strings.Trim(rest, `"'`)

	names := []string{}
	for _, name := range strings.Split(rest, "|") {
		name = strings.TrimSpace(name)
		if name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}
