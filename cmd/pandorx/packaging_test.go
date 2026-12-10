package main

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/executable"
)

func TestPackagingArtifactsExistAndAreValid(t *testing.T) {
	// Test .goreleaser.yaml
	goreleaserData, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatalf("read .goreleaser.yaml: %v", err)
	}
	content := string(goreleaserData)
	for _, targetOS := range []string{"linux", "darwin", "windows"} {
		if !strings.Contains(content, targetOS) {
			t.Errorf(".goreleaser.yaml does not declare OS %s", targetOS)
		}
	}
	if !strings.Contains(content, "./cmd/pandorx") && !strings.Contains(content, "main: ./cmd/pandorx") {
		t.Errorf(".goreleaser.yaml does not target ./cmd/pandorx")
	}

	// Test pandorx.rb (Homebrew formula)
	brewData, err := os.ReadFile("../../pandorx.rb")
	if err != nil {
		t.Fatalf("read pandorx.rb: %v", err)
	}
	brewContent := string(brewData)
	if !strings.Contains(brewContent, "class Pandorx < Formula") {
		t.Errorf("pandorx.rb missing class Pandorx < Formula")
	}
	if !strings.Contains(brewContent, "def install") {
		t.Errorf("pandorx.rb missing def install")
	}
	if !strings.Contains(brewContent, `bin.install "pandorx"`) {
		t.Errorf("pandorx.rb missing bin.install \"pandorx\"")
	}
}

// releaseConfig is the part of .goreleaser.yaml that the release of the
// product depends on.
type releaseConfig struct {
	Version     int    `yaml:"version"`
	ProjectName string `yaml:"project_name"`
	Builds      []struct {
		ID     string   `yaml:"id"`
		Main   string   `yaml:"main"`
		Binary string   `yaml:"binary"`
		Goos   []string `yaml:"goos"`
	} `yaml:"builds"`
	Archives []struct {
		Formats         []string `yaml:"formats"`
		FormatOverrides []struct {
			Goos    string   `yaml:"goos"`
			Formats []string `yaml:"formats"`
		} `yaml:"format_overrides"`
	} `yaml:"archives"`
}

// TestTheReleaseConfigurationIsValid parses the configuration of the release
// and checks the promises it makes: it builds the binary of the command for
// the three supported systems, and it packages the archive of Windows as a
// zip.
func TestTheReleaseConfigurationIsValid(t *testing.T) {
	data, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatalf("read .goreleaser.yaml: %v", err)
	}

	var config releaseConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatalf("the release configuration is not valid YAML: %v", err)
	}

	if config.Version != 2 {
		t.Errorf("the release configuration declares the version %d, want 2", config.Version)
	}
	if config.ProjectName != "pandorx" {
		t.Errorf("the release is named %q, want pandorx", config.ProjectName)
	}
	if len(config.Builds) != 1 {
		t.Fatalf("the release builds %d binaries, want one", len(config.Builds))
	}

	build := config.Builds[0]
	if build.Main != "./cmd/pandorx" {
		t.Errorf("the release builds %q, want ./cmd/pandorx", build.Main)
	}
	if build.Binary != "pandorx" {
		t.Errorf("the release names the binary %q, want pandorx", build.Binary)
	}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		if !contains(build.Goos, goos) {
			t.Errorf("the release does not build for %s", goos)
		}
	}

	if len(config.Archives) != 1 {
		t.Fatalf("the release packages %d archives, want one", len(config.Archives))
	}
	archive := config.Archives[0]
	if !contains(archive.Formats, "tar.gz") {
		t.Errorf("the archive is a %v, want a tar.gz", archive.Formats)
	}
	windows := []string{}
	for _, override := range archive.FormatOverrides {
		if override.Goos == "windows" {
			windows = override.Formats
		}
	}
	if !contains(windows, "zip") {
		t.Errorf("the archive of Windows is a %v, want a zip", windows)
	}
}

// TestTheBinaryNameFollowsTheOperatingSystem checks the name the binary
// takes in each supported system: Windows names its executables with the
// .exe extension, the other systems do not.
func TestTheBinaryNameFollowsTheOperatingSystem(t *testing.T) {
	tests := []struct {
		goos string
		want []string
	}{
		{goos: "linux", want: []string{"pandorx"}},
		{goos: "darwin", want: []string{"pandorx"}},
		{goos: "windows", want: []string{"pandorx.exe"}},
	}
	for _, tc := range tests {
		t.Run(tc.goos, func(t *testing.T) {
			got := executable.NamesFor(tc.goos, "pandorx")
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("the names of the binary in %s are %v, want %v", tc.goos, got, tc.want)
			}
		})
	}
}

// contains reports whether the list holds the value.
func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
