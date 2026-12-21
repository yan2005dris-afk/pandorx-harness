package capabilities

import (
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

type SkillMetadata struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Trigger     string `yaml:"trigger"`
	License     string `yaml:"license"`
}

// ParseSkillMetadata reads the YAML frontmatter from a SKILL.md.
func ParseSkillMetadata(content []byte) (SkillMetadata, error) {
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	if len(lines) < 2 || lines[0] != "---" {
		return SkillMetadata{}, errors.New("the file has no frontmatter")
	}
	for i := 1; i < len(lines); i++ {
		if lines[i] != "---" {
			continue
		}
		var meta SkillMetadata
		if err := yaml.Unmarshal([]byte(strings.Join(lines[1:i], "\n")), &meta); err != nil {
			return SkillMetadata{}, fmt.Errorf("the frontmatter does not parse: %w", err)
		}
		meta.Name, meta.Description = strings.TrimSpace(meta.Name), strings.TrimSpace(meta.Description)
		if meta.Name == "" || meta.Description == "" {
			return SkillMetadata{}, errors.New("the frontmatter must declare a name and description")
		}
		return meta, nil
	}
	return SkillMetadata{}, errors.New("the file has no closing frontmatter delimiter")
}
