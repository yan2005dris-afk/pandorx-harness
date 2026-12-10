package domain

import (
	"encoding/json"
	"fmt"
	"strings"
)

const InputQuestionPrefix = "PANDORX_NEEDS_INPUT "

type QuestionOption struct {
	Label       string `json:"label"`
	Recommended bool   `json:"recommended,omitempty"`
}

type InputQuestion struct {
	Question    string           `json:"question,omitempty"`
	Options     []QuestionOption `json:"options,omitempty"`
	MultiSelect bool             `json:"multi_select,omitempty"`
}

func ParseInputQuestion(output string) (*InputQuestion, error) {
	raw, ok := strings.CutPrefix(strings.TrimSpace(output), InputQuestionPrefix)
	if !ok {
		return nil, nil
	}
	var q InputQuestion
	if err := json.Unmarshal([]byte(raw), &q); err != nil {
		return nil, fmt.Errorf("invalid worker question: %w", err)
	}
	if strings.TrimSpace(q.Question) == "" || q.MultiSelect && len(q.Options) == 0 {
		return nil, fmt.Errorf("invalid worker question or selection mode")
	}
	seen := map[string]bool{}
	for _, opt := range q.Options {
		if strings.TrimSpace(opt.Label) == "" || seen[opt.Label] {
			return nil, fmt.Errorf("empty or duplicate question option")
		}
		seen[opt.Label] = true
	}
	return &q, nil
}

func (q InputQuestion) Selection(labels []string) (string, error) {
	if len(labels) == 0 || !q.MultiSelect && len(labels) != 1 {
		return "", fmt.Errorf("invalid number of selections")
	}
	available := map[string]bool{}
	for _, opt := range q.Options {
		available[opt.Label] = true
	}
	for _, label := range labels {
		if !available[label] {
			return "", fmt.Errorf("unknown or repeated selection %q", label)
		}
		delete(available, label)
	}
	b, err := json.Marshal(labels)
	return string(b), err
}
