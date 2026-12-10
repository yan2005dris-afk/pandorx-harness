package git

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

// UpdateStatusFile rewrites a work-item document through a sibling temporary
// file, replacing its metadata Status or inserting one when none exists.
func UpdateStatusFile(path, status string) error {
	if !pdddomain.IsCanonicalStatus(status) {
		return fmt.Errorf("pdd doctor: invalid canonical status %q", status)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("pdd doctor: refusing to update symlink %q", path)
	}
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(path), ".pdd-status-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := rewriteStatus(in, tmp, status); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	keep = true
	return nil
}

func rewriteStatus(in io.Reader, out io.Writer, status string) (int, error) {
	content, err := io.ReadAll(in)
	if err != nil {
		return 0, err
	}
	doc := pdddomain.InspectStatusDocument(content)
	count := len(doc.Fields)
	if count > 1 {
		return count, fmt.Errorf("pdd doctor: document has %d Status fields in its metadata region", count)
	}
	if count == 0 {
		content = pdddomain.InsertStatusInHeader(content, status)
	} else {
		field := doc.Fields[0]
		replacement := []byte(field.Prefix + status + field.Ending)
		updated := make([]byte, 0, len(content)-(field.End-field.Start)+len(replacement))
		updated = append(updated, content[:field.Start]...)
		updated = append(updated, replacement...)
		content = append(updated, content[field.End:]...)
	}
	written, err := out.Write(content)
	if err != nil {
		return count, err
	}
	if written != len(content) {
		return count, io.ErrShortWrite
	}
	return count, nil
}
