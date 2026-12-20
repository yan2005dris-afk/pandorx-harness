package project

import (
	"strings"
	"testing"
)

func TestEveryStageHasAQuestion(t *testing.T) {
	questions := Questions()
	if len(questions) != len(Stages) {
		t.Fatalf("got %d questions, want %d", len(questions), len(Stages))
	}
	for i, question := range questions {
		if question.ID != string(Stages[i]) {
			t.Fatalf("questions[%d].ID = %q, want %q", i, question.ID, Stages[i])
		}
		if err := question.Validate(); err != nil {
			t.Fatalf("questions[%d]: %v", i, err)
		}
	}
}

func TestEveryQuestionHasAFreeTextOption(t *testing.T) {
	for _, question := range Questions() {
		if _, ok := question.FindOther(); !ok {
			t.Fatalf("question %q has no option that expects an answer", question.ID)
		}
	}
}

func TestQuestionForReturnsTheQuestionOfAStage(t *testing.T) {
	question, ok := QuestionFor(StageAuthSecurity)
	if !ok {
		t.Fatal("expected a question for the auth stage")
	}
	if question.Text != "Does the system require user authentication?" {
		t.Fatalf("text = %q", question.Text)
	}
	if _, ok := QuestionFor("nope"); ok {
		t.Fatal("expected no question for an unknown stage")
	}
}

func TestFollowUpsAreAttachedWhereTheADRDefinesThem(t *testing.T) {
	cases := []struct {
		stage  Stage
		letter string
		want   string
	}{
		{stage: StageScopeMVP, letter: "A", want: "scope_mvp.features"},
		{stage: StageDataArchitecture, letter: "A", want: "data_architecture.orm"},
		{stage: StageAuthSecurity, letter: "C", want: "auth_security.compliance"},
		{stage: StageAuthSecurity, letter: "D", want: "auth_security.compliance"},
		{stage: StageAuthSecurity, letter: "E", want: "auth_security.compliance"},
		{stage: StageInfrastructureDeployment, letter: "B", want: "infrastructure_deployment.cicd"},
		{stage: StageInfrastructureDeployment, letter: "C", want: "infrastructure_deployment.cicd"},
		{stage: StageInfrastructureDeployment, letter: "D", want: "infrastructure_deployment.cicd"},
	}
	for _, tc := range cases {
		t.Run(string(tc.stage)+"/"+tc.letter, func(t *testing.T) {
			question, ok := QuestionFor(tc.stage)
			if !ok {
				t.Fatal("no question for the stage")
			}
			option, ok := question.Find(tc.letter)
			if !ok {
				t.Fatalf("no option %q", tc.letter)
			}
			if len(option.FollowUps) == 0 {
				t.Fatalf("option %q has no follow up", tc.letter)
			}
			if option.FollowUps[0].ID != tc.want {
				t.Fatalf("follow up = %q, want %q", option.FollowUps[0].ID, tc.want)
			}
			if err := option.FollowUps[0].Validate(); err != nil {
				t.Fatalf("follow up is invalid: %v", err)
			}
		})
	}
}

func TestOptionsWithoutAFollowUpHaveNone(t *testing.T) {
	question, ok := QuestionFor(StageAuthSecurity)
	if !ok {
		t.Fatal("no question for the auth stage")
	}
	option, ok := question.Find("A")
	if !ok {
		t.Fatal("no option A")
	}
	if len(option.FollowUps) != 0 {
		t.Fatalf("option A has follow ups: %v", option.FollowUps)
	}
}

func TestQuestionValidate(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*Question)
		wantErr string
	}{
		{name: "valid", mutate: func(*Question) {}},
		{name: "missing id", mutate: func(q *Question) { q.ID = "" }, wantErr: "ID is required"},
		{name: "missing text", mutate: func(q *Question) { q.Text = "" }, wantErr: "text is required"},
		{name: "no options", mutate: func(q *Question) { q.Options = nil }, wantErr: "options are required"},
		{
			name: "duplicate letter",
			mutate: func(q *Question) {
				q.Options = []Option{{Letter: "A", Label: "one"}, {Letter: "A", Label: "two"}}
			},
			wantErr: "duplicate option",
		},
		{
			name: "option without a label",
			mutate: func(q *Question) {
				q.Options = []Option{{Letter: "A"}}
			},
			wantErr: "has no label",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := Question{
				ID:      "system_nature",
				Text:    "What type of system are you building?",
				Options: []Option{{Letter: "A", Label: "one"}},
			}
			tc.mutate(&q)
			err := q.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestTheQuestionsKeepTheWordingOfTheADR(t *testing.T) {
	cases := map[Stage]string{
		StageSystemNature:             "What is the domain, business model and type of system you are building?",
		StageScopeMVP:                 "What is the lifecycle maturity of this system and the scope of this intervention?",
		StageConcurrencyLoad:          "What is the expected usage volume and performance profile?",
		StageDataArchitecture:         "How will the system store and manage data?",
		StageAuthSecurity:             "Does the system require user authentication?",
		StageTestingStrategy:          "What testing approach do you want from the start?",
		StageInfrastructureDeployment: "How will this system be deployed and run?",
		StageObservability:            "How will you monitor the system in production?",
	}
	for stage, text := range cases {
		question, ok := QuestionFor(stage)
		if !ok {
			t.Fatalf("no question for %q", stage)
		}
		if question.Text != text {
			t.Fatalf("%q text = %q, want %q", stage, question.Text, text)
		}
	}
}
