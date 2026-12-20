package lineage

import (
	"strings"
	"testing"
)

func TestSlugDerivation(t *testing.T) {
	cases := []struct {
		name     string
		workItem string
		want     string
	}{
		{"lowercases the name", "Add A Ping Endpoint", "add-a-ping-endpoint"},
		{"strips the accents", "Añadir café", "anadir-cafe"},
		{"strips the tilde of the n", "Ñandú", "nandu"},
		{"replaces the punctuation", "add a /ping endpoint", "add-a-ping-endpoint"},
		{"collapses the repeated dashes", "a---b", "a-b"},
		{"trims the surrounding dashes", "--lead--", "lead"},
		{"rejects an empty name", "", ""},
		{"rejects a name of dashes", "---", ""},
		{"rejects a name of punctuation", "!!!", ""},
		{"truncates to 48 characters", strings.Repeat("a", 60), strings.Repeat("a", 48)},
		{"trims the dash of the truncation", strings.Repeat("a", 47) + "-b", strings.Repeat("a", 47)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Slug(tc.workItem)
			if got != tc.want {
				t.Fatalf("Slug(%q) = %q, want %q", tc.workItem, got, tc.want)
			}
		})
	}
}

func TestSlugNeverEndsWithADash(t *testing.T) {
	got := Slug(strings.Repeat("a ", 40))
	if len(got) > SlugMaxLength {
		t.Fatalf("slug of %d characters, want at most %d", len(got), SlugMaxLength)
	}
	if strings.HasSuffix(got, "-") {
		t.Fatalf("slug %q ends with a dash", got)
	}
}

func TestArtifactValidateAcceptsACompleteArtifact(t *testing.T) {
	a := Artifact{
		WorkItem: "add a ping endpoint",
		Stage:    ArtifactStagePlan,
		Title:    "claude-flow",
		Body:     "the plan of the work",
	}
	if err := a.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestArtifactValidateRejectsEveryMissingPart(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Artifact)
		want   string
	}{
		{
			name:   "empty work item",
			mutate: func(a *Artifact) { a.WorkItem = "" },
			want:   "work item is required",
		},
		{
			name:   "blank work item",
			mutate: func(a *Artifact) { a.WorkItem = "   " },
			want:   "work item is required",
		},
		{
			name:   "unknown stage",
			mutate: func(a *Artifact) { a.Stage = ArtifactStage("deploy") },
			want:   "unknown stage",
		},
		{
			name:   "empty title",
			mutate: func(a *Artifact) { a.Title = "" },
			want:   "title is required",
		},
		{
			name:   "empty body",
			mutate: func(a *Artifact) { a.Body = "" },
			want:   "body is required",
		},
		{
			name:   "work item without slug",
			mutate: func(a *Artifact) { a.WorkItem = "!!!" },
			want:   "leaves no slug",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := Artifact{
				WorkItem: "add a ping endpoint",
				Stage:    ArtifactStagePlan,
				Title:    "claude-flow",
				Body:     "the plan of the work",
			}
			tc.mutate(&a)
			err := a.Validate()
			if err == nil {
				t.Fatal("expected the artifact to be rejected")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err.Error(), tc.want)
			}
		})
	}
}

func TestArtifactStageFileName(t *testing.T) {
	cases := []struct {
		name  string
		stage ArtifactStage
		want  string
	}{
		{"plan", ArtifactStagePlan, "plan.md"},
		{"apply", ArtifactStageApply, "apply.md"},
		{"review", ArtifactStageReview, "review.md"},
		{"unknown stage has no file", ArtifactStage("deploy"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.stage.FileName(); got != tc.want {
				t.Fatalf("FileName() = %q, want %q", got, tc.want)
			}
		})
	}
}
