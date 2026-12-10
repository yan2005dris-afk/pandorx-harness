package knowledge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// UnmarshalJSON accepts plain text or a structured gotcha in content.
func (in *RememberProjectInput) UnmarshalJSON(data []byte) error {
	type plainInput RememberProjectInput
	var decoded plainInput
	wire := struct {
		*plainInput
		Content json.RawMessage `json:"content"`
	}{plainInput: &decoded}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}

	content := bytes.TrimSpace(wire.Content)
	if len(content) > 0 && content[0] == '{' {
		if len(content) > MaxContentSize {
			return fmt.Errorf("content object exceeds maximum allowed size (%d bytes)", MaxContentSize)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(content, &fields); err != nil {
			return fmt.Errorf("content: %w", err)
		}
		var gotcha project.GotchaContent
		destinations := map[string]*string{
			"symptom": &gotcha.Symptom, "root_cause": &gotcha.RootCause,
			"fix": &gotcha.Fix, "verification": &gotcha.Verification,
			"prevention": &gotcha.Prevention,
		}
		for key, raw := range fields {
			destination, ok := destinations[key]
			if !ok {
				return fmt.Errorf("content: unknown gotcha field %q", key)
			}
			if len(raw) == 0 || raw[0] != '"' {
				return fmt.Errorf("content.%s must be a string", key)
			}
			if err := json.Unmarshal(raw, destination); err != nil {
				return fmt.Errorf("content.%s: %w", key, err)
			}
		}
		decoded.GotchaContent = &gotcha
	} else if len(content) > 0 {
		if err := json.Unmarshal(content, &decoded.Content); err != nil {
			return fmt.Errorf("content must be a string or a gotcha object: %w", err)
		}
	}
	*in = RememberProjectInput(decoded)
	return nil
}

func renderGotchaContent(content project.GotchaContent) (string, error) {
	sections := []struct {
		field, label, value string
		required            bool
	}{
		{"symptom", "Symptom", content.Symptom, true},
		{"root_cause", "Root cause", content.RootCause, true},
		{"fix", "Fix", content.Fix, true},
		{"verification", "Verification", content.Verification, false},
		{"prevention", "Prevention", content.Prevention, false},
	}
	var markdown []string
	for _, section := range sections {
		value := strings.TrimSpace(section.value)
		if value == "" {
			if section.required {
				return "", fmt.Errorf("knowledge service: content.%s is required", section.field)
			}
			continue
		}
		markdown = append(markdown, "**"+section.label+"**\n\n"+value)
	}
	return strings.Join(markdown, "\n\n"), nil
}
