package run_flow

import (
	"sort"
	"strings"
)

// WorkspaceObserver reports the state of a workspace: one "path|signature"
// line per file, sorted. Two equal observations mean the workspace did not
// change between them, and DescribeChange turns two of them into the list of
// files the work touched. It is the fact the empty-change guard stands on: the verdict
// of a review says nothing about a work that wrote nothing.
type WorkspaceObserver interface {
	Observe(dir string) (string, error)
}

// EscalationEmptyChange is the reason of a delegation escalated because the
// worker left the workspace as it found it.
const EscalationEmptyChange = "empty-change"

// DescribeChange lists the files that differ between two observations, one per
// line, prefixed with added, modified or deleted. It returns "" when nothing
// changed.
func DescribeChange(before, after string) string {
	parse := func(o string) map[string]string {
		m := map[string]string{}
		for _, l := range strings.Split(o, "\n") {
			if l == "" {
				continue
			}
			path, sig, _ := strings.Cut(l, "|")
			m[path] = sig
		}
		return m
	}
	b, a := parse(before), parse(after)
	var out []string
	for p, sig := range a {
		old, ok := b[p]
		switch {
		case !ok:
			out = append(out, "added "+p)
		case old != sig:
			out = append(out, "modified "+p)
		}
	}
	for p := range b {
		if _, ok := a[p]; !ok {
			out = append(out, "deleted "+p)
		}
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}
