package skills

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
)

// skillBody is the body of a skill: what its frontmatter says and the
// bytes that hold it.
type skillBody struct {
	// Name is the name the frontmatter declares.
	Name string

	// Description is what the frontmatter says the skill is for.
	Description string

	// Trigger is the semantic trigger phrase declared in frontmatter, when present.
	Trigger string

	// License is the license declared in frontmatter, when present.
	License string

	// Content is the whole file, frontmatter included: that is what the
	// canonical holds.
	Content []byte

	// Resources are the supported files alongside a local SKILL.md.
	Resources map[string]capabilities.SkillResource

	// Digest is the fingerprint of the content.
	Digest string
}

// parseSkill reads the frontmatter of a SKILL.md.
//
// A file without frontmatter is not a skill: no agent recognizes it, and
// publishing it would put something in the home of the person that does
// nothing. The frontmatter has to name the skill and say what it is for.
func parseSkill(content []byte) (skillBody, error) {
	meta, err := capabilities.ParseSkillMetadata(content)
	if err != nil {
		return skillBody{}, err
	}
	return skillBody{
		Name: meta.Name, Description: meta.Description, Trigger: meta.Trigger, License: meta.License,
		Content: content, Digest: digest(content),
	}, nil
}

// digest returns the fingerprint of some bytes.
//
// The fingerprint is what tells a body pandorx wrote apart from one that
// somebody edited afterwards: the same bytes have the same fingerprint,
// and different bytes do not.
func digest(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}
