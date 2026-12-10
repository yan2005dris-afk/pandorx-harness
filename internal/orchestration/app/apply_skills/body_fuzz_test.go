package apply_skills

import (
	"bytes"
	"testing"
)

func FuzzParseSkill(f *testing.F) {
	f.Add([]byte("---\nname: sample\ndescription: sample description\n---\n# Sample\n"))
	f.Add([]byte("---\r\nname: sample\r\ndescription: Windows line endings\r\n---\r\n"))
	f.Add([]byte("---\nname: [\n---\n"))
	f.Add([]byte("---\nname: sample\ndescription: missing delimiter\n"))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, input []byte) {
		result, err := parseSkill(input)
		if err != nil {
			return
		}
		if result.Name == "" || result.Description == "" {
			t.Fatal("parsed skill is missing required metadata")
		}
		if !bytes.Equal(result.Content, input) || result.Digest != digest(input) {
			t.Fatal("parsed skill does not preserve its input and digest")
		}
	})
}
