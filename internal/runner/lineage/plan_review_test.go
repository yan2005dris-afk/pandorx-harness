package lineage

import "testing"

func TestPlanFinding_Validate(t *testing.T) {
	tests := []struct {
		name    string
		finding PlanFinding
		wantErr bool
	}{
		{
			name: "valid finding",
			finding: PlanFinding{
				SpecRef:         "S1",
				MissingScenario: "no error handling for nil input",
				ExpectedResult:  "function returns error on nil",
			},
			wantErr: false,
		},
		{
			name: "empty spec_ref",
			finding: PlanFinding{
				SpecRef:         "",
				MissingScenario: "missing scenario",
				ExpectedResult:  "expected result",
			},
			wantErr: true,
		},
		{
			name: "whitespace-only spec_ref",
			finding: PlanFinding{
				SpecRef:         "   ",
				MissingScenario: "missing scenario",
				ExpectedResult:  "expected result",
			},
			wantErr: true,
		},
		{
			name: "empty missing_scenario",
			finding: PlanFinding{
				SpecRef:         "S2",
				MissingScenario: "",
				ExpectedResult:  "expected result",
			},
			wantErr: true,
		},
		{
			name: "whitespace-only missing_scenario",
			finding: PlanFinding{
				SpecRef:         "S2",
				MissingScenario: "  \t  ",
				ExpectedResult:  "expected result",
			},
			wantErr: true,
		},
		{
			name: "empty expected_result",
			finding: PlanFinding{
				SpecRef:         "S3",
				MissingScenario: "missing scenario",
				ExpectedResult:  "",
			},
			wantErr: true,
		},
		{
			name: "whitespace-only expected_result",
			finding: PlanFinding{
				SpecRef:         "S3",
				MissingScenario: "missing scenario",
				ExpectedResult:  "   ",
			},
			wantErr: true,
		},
		{
			name: "all fields empty",
			finding: PlanFinding{
				SpecRef:         "",
				MissingScenario: "",
				ExpectedResult:  "",
			},
			wantErr: true,
		},
		{
			name: "sub-spec reference",
			finding: PlanFinding{
				SpecRef:         "S2.3",
				MissingScenario: "edge case not covered",
				ExpectedResult:  "sub-spec passes independently",
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.finding.Validate()
			if tt.wantErr && err == nil {
				t.Error("expected error, got nil")
			}
			if !tt.wantErr && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
		})
	}
}

func TestPlanReviewResult_Validate(t *testing.T) {
	tests := []struct {
		name    string
		result  PlanReviewResult
		wantErr bool
	}{
		{
			name: "valid review with findings",
			result: PlanReviewResult{
				Valid: true,
				Findings: []PlanFinding{
					{SpecRef: "S1", MissingScenario: "no error path", ExpectedResult: "error returned"},
					{SpecRef: "S2", MissingScenario: "missing timeout", ExpectedResult: "timeout after 30s"},
				},
			},
			wantErr: false,
		},
		{
			name: "valid review with no findings (clean review)",
			result: PlanReviewResult{
				Valid:    true,
				Findings: []PlanFinding{},
			},
			wantErr: false,
		},
		{
			name: "valid review with nil findings (clean review)",
			result: PlanReviewResult{
				Valid:    true,
				Findings: nil,
			},
			wantErr: false,
		},
		{
			name: "invalid review (valid=false) skips finding validation",
			result: PlanReviewResult{
				Valid: false,
				Error: "provider returned unparseable output",
				Findings: []PlanFinding{
					{SpecRef: "", MissingScenario: "", ExpectedResult: ""},
				},
			},
			wantErr: false,
		},
		{
			name: "valid review with invalid finding (empty spec_ref)",
			result: PlanReviewResult{
				Valid: true,
				Findings: []PlanFinding{
					{SpecRef: "", MissingScenario: "scenario", ExpectedResult: "result"},
				},
			},
			wantErr: true,
		},
		{
			name: "valid review with second finding invalid",
			result: PlanReviewResult{
				Valid: true,
				Findings: []PlanFinding{
					{SpecRef: "S1", MissingScenario: "ok", ExpectedResult: "ok"},
					{SpecRef: "S2", MissingScenario: "", ExpectedResult: "ok"},
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.result.Validate()
			if tt.wantErr && err == nil {
				t.Error("expected error, got nil")
			}
			if !tt.wantErr && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
		})
	}
}
