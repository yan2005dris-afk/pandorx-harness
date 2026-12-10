package tui

// walkCursor moves a cursor inside a list, and stops at the ends.
func walkCursor(cursor, delta, length int) int {
	if length <= 0 {
		return 0
	}
	cursor += delta
	if cursor < 0 {
		return 0
	}
	if cursor >= length {
		return length - 1
	}
	return cursor
}
