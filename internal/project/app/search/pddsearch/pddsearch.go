package pddsearch

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// TaskItem represents a structured task extracted from PDD markdown files.
type TaskItem struct {
	ID         string `json:"id"`
	SpecRef    string `json:"spec_ref,omitempty"`
	Title      string `json:"title"`
	Status     string `json:"status"` // "pending" or "completed"
	Feature    string `json:"feature"`
	Filepath   string `json:"filepath"`
	LineNumber int    `json:"line_number"`
}

// SpecItem represents a structured spec (S1..Sn) extracted from PDD markdown files.
type SpecItem struct {
	SpecRef    string `json:"spec_ref"`
	Title      string `json:"title"`
	Feature    string `json:"feature"`
	Filepath   string `json:"filepath"`
	LineNumber int    `json:"line_number"`
}

// SearchTaskOptions options for searching tasks.
type SearchTaskOptions struct {
	Workspace string
	Query     string
	Status    string // "pending", "completed", or "" for all
	Feature   string
}

// SearchSpecOptions options for searching specs.
type SearchSpecOptions struct {
	Query   string
	Feature string
}

var (
	taskRegex = regexp.MustCompile(`^-\s*\[([ xX])\]\s*([A-Za-z0-9_-]+):\s*(.*)$`)
	specRegex = regexp.MustCompile(`^(S\d+)\.\s*(.*)$`)
)

// SearchTasks extracts task checkboxes from specs and canonical Kanban cards.
func SearchTasks(opts SearchTaskOptions) ([]TaskItem, error) {
	root := opts.Workspace
	if root == "" {
		root = "."
	}
	var taskFiles []string
	for _, column := range []string{"tasks", "plan", "progress", "review", "archive"} {
		files, err := fs.Glob(os.DirFS(root), "pdd/"+column+"/*.md")
		if err != nil {
			return nil, err
		}
		taskFiles = append(taskFiles, files...)
	}

	var allTasks []TaskItem

	for _, file := range taskFiles {
		feature := strings.TrimSuffix(filepath.Base(file), ".md")
		if opts.Feature != "" && !strings.EqualFold(feature, opts.Feature) && !strings.Contains(strings.ToLower(feature), strings.ToLower(opts.Feature)) {
			continue
		}

		items, err := parseTasksFromFile(filepath.Join(root, file), feature)
		if err != nil {
			continue
		}

		for _, item := range items {
			if opts.Status != "" && opts.Status != "all" && !strings.EqualFold(item.Status, opts.Status) {
				continue
			}
			if opts.Query != "" && !strings.Contains(strings.ToLower(item.Title), strings.ToLower(opts.Query)) &&
				!strings.Contains(strings.ToLower(item.ID), strings.ToLower(opts.Query)) {
				continue
			}
			item.Filepath = filepath.FromSlash(file)
			allTasks = append(allTasks, item)
		}
	}

	sort.Slice(allTasks, func(i, j int) bool {
		if allTasks[i].Feature != allTasks[j].Feature {
			return allTasks[i].Feature < allTasks[j].Feature
		}
		return allTasks[i].LineNumber < allTasks[j].LineNumber
	})

	return allTasks, nil
}

func parseTasksFromFile(path, feature string) ([]TaskItem, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var tasks []TaskItem
	scanner := bufio.NewScanner(f)
	lineNum := 0
	inTasksSection := false

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())

		if strings.HasPrefix(line, "## Tasks") {
			inTasksSection = true
			continue
		}
		if inTasksSection && strings.HasPrefix(line, "## ") {
			inTasksSection = false
		}

		if inTasksSection {
			matches := taskRegex.FindStringSubmatch(line)
			if len(matches) == 4 {
				status := "pending"
				if strings.ToLower(matches[1]) == "x" {
					status = "completed"
				}

				taskID := matches[2]
				desc := matches[3]

				// Try to extract spec reference (e.g. (S1) or (S1, S2))
				specRef := ""
				if idx := strings.LastIndex(desc, "("); idx != -1 {
					sub := desc[idx:]
					if strings.Contains(sub, "S") && strings.HasSuffix(sub, ")") {
						specRef = strings.Trim(sub, "()")
					}
				}

				tasks = append(tasks, TaskItem{
					ID:         taskID,
					SpecRef:    specRef,
					Title:      desc,
					Status:     status,
					Feature:    feature,
					Filepath:   path,
					LineNumber: lineNum,
				})
			}
		}
	}

	return tasks, scanner.Err()
}

// SearchSpecs parses pdd/tasks/*.md files extracting numbered specifications (S1..Sn).
func SearchSpecs(opts SearchSpecOptions) ([]SpecItem, error) {
	taskFiles, err := filepath.Glob("pdd/tasks/*.md")
	if err != nil {
		return nil, fmt.Errorf("globbing pdd/tasks: %w", err)
	}

	var allSpecs []SpecItem

	for _, file := range taskFiles {
		feature := strings.TrimSuffix(filepath.Base(file), ".md")
		if opts.Feature != "" && !strings.EqualFold(feature, opts.Feature) && !strings.Contains(strings.ToLower(feature), strings.ToLower(opts.Feature)) {
			continue
		}

		items, err := parseSpecsFromFile(file, feature)
		if err != nil {
			continue
		}

		for _, item := range items {
			if opts.Query != "" && !strings.Contains(strings.ToLower(item.Title), strings.ToLower(opts.Query)) &&
				!strings.Contains(strings.ToLower(item.SpecRef), strings.ToLower(opts.Query)) {
				continue
			}
			allSpecs = append(allSpecs, item)
		}
	}

	sort.Slice(allSpecs, func(i, j int) bool {
		if allSpecs[i].Feature != allSpecs[j].Feature {
			return allSpecs[i].Feature < allSpecs[j].Feature
		}
		return allSpecs[i].LineNumber < allSpecs[j].LineNumber
	})

	return allSpecs, nil
}

func parseSpecsFromFile(path, feature string) ([]SpecItem, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var specs []SpecItem
	scanner := bufio.NewScanner(f)
	lineNum := 0
	inSpecsSection := false
	var currentSpec *SpecItem

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())

		if strings.HasPrefix(line, "## Specs") {
			inSpecsSection = true
			continue
		}
		if inSpecsSection && strings.HasPrefix(line, "## ") {
			inSpecsSection = false
			if currentSpec != nil {
				specs = append(specs, *currentSpec)
				currentSpec = nil
			}
		}

		if inSpecsSection {
			matches := specRegex.FindStringSubmatch(line)
			if len(matches) == 3 {
				if currentSpec != nil {
					specs = append(specs, *currentSpec)
				}
				currentSpec = &SpecItem{
					SpecRef:    matches[1],
					Title:      matches[2],
					Feature:    feature,
					Filepath:   path,
					LineNumber: lineNum,
				}
			} else if currentSpec != nil && line != "" {
				// Accumulate multi-line spec details into title for comprehensive search
				currentSpec.Title += " " + line
			}
		}
	}

	if currentSpec != nil {
		specs = append(specs, *currentSpec)
	}

	return specs, scanner.Err()
}
