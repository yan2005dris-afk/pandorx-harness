package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestDBExecuteReadOnlyAndExplicitWrite(t *testing.T) {
	path := createDBHubFixture(t)
	cases := []struct {
		name, statement, wantError, wantResult, wantRow string
		allowWrite, hasRowsAffected                     bool
		maxRows                                         int
		rowsAffected                                    int64
	}{
		{name: "explicit write", statement: "INSERT INTO task_records(label) VALUES ('allowed')", allowWrite: true, wantResult: "mutation", hasRowsAffected: true, rowsAffected: 1},
		{name: "CTE writes require opt-in", statement: "WITH selected AS (SELECT id FROM task_records) UPDATE task_records SET label = 'blocked' WHERE id IN (SELECT id FROM selected)", wantError: "--allow-write"},
		{name: "CTE update affects zero rows", statement: "WITH selected AS (SELECT id FROM task_records WHERE label = 'missing') UPDATE task_records SET label = 'missing' WHERE id IN (SELECT id FROM selected)", allowWrite: true, wantResult: "mutation", hasRowsAffected: true},
		{name: "read query", statement: "SELECT label FROM task_records ORDER BY id", wantResult: "query", wantRow: "allowed"},
		{name: "read CTE query", statement: "WITH selected AS (SELECT label FROM task_records WHERE label = 'allowed') SELECT label FROM selected", wantResult: "query", wantRow: "allowed"},
		{name: "CTE update returning rows", statement: "WITH selected AS (SELECT id FROM task_records WHERE label = 'allowed') UPDATE task_records SET label = label || '!' WHERE id IN (SELECT id FROM selected) RETURNING label", allowWrite: true, wantResult: "query", wantRow: "allowed!", hasRowsAffected: true, rowsAffected: 1},
		{name: "query row limit", statement: "SELECT 1 AS value UNION ALL SELECT 2", maxRows: 1, wantResult: "truncated"},
		{name: "reject excessive row limit", statement: "SELECT 1", maxRows: 10001, wantError: "--max-rows"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"execute", "--database", path, "--sql", tc.statement}
			if tc.allowWrite {
				args = append(args, "--allow-write")
			}
			if tc.maxRows > 0 {
				args = append(args, "--max-rows", strconv.Itoa(tc.maxRows))
			}
			output, err := runDBCommand(t, args...)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("error = %v, want it to contain %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			switch tc.wantResult {
			case "mutation":
				var result struct {
					RowsAffected *int64 `json:"rows_affected"`
				}
				if err := json.Unmarshal(output, &result); err != nil || result.RowsAffected == nil || *result.RowsAffected != tc.rowsAffected {
					t.Fatalf("write result = %s, err=%v", output, err)
				}
			case "query":
				var result struct {
					Columns      []string `json:"columns"`
					Rows         [][]any  `json:"rows"`
					RowsAffected *int64   `json:"rows_affected"`
				}
				if err := json.Unmarshal(output, &result); err != nil || len(result.Columns) != 1 || len(result.Rows) != 1 || result.Rows[0][0] != tc.wantRow {
					t.Fatalf("query result = %s, err=%v", output, err)
				}
				if tc.hasRowsAffected && (result.RowsAffected == nil || *result.RowsAffected != tc.rowsAffected) {
					t.Fatalf("query rows_affected = %v, want %d", result.RowsAffected, tc.rowsAffected)
				}
			case "truncated":
				var result struct {
					Rows      [][]any `json:"rows"`
					Truncated bool    `json:"truncated"`
				}
				if err := json.Unmarshal(output, &result); err != nil || len(result.Rows) != 1 || !result.Truncated {
					t.Fatalf("limited query result = %s, err=%v", output, err)
				}
			}
		})
	}
	output, err := runDBCommand(t, "execute", "--database", path, "--sql", "SELECT label FROM task_records WHERE label LIKE 'allowed%'")
	if err != nil || !strings.Contains(string(output), `"allowed!"`) {
		t.Fatalf("post-update query = %s, err=%v; want one execution", output, err)
	}
}

func TestDBSearchObjectsFiltersCaseInsensitively(t *testing.T) {
	path := createDBHubFixture(t)
	for _, tc := range []struct {
		query string
		want  int
	}{{query: "TASK", want: 3}, {query: "missing", want: 0}, {query: "", want: 3}} {
		t.Run(tc.query, func(t *testing.T) {
			output, err := runDBCommand(t, "search-objects", "--database", path, "--query", tc.query)
			if err != nil {
				t.Fatalf("search objects: %v", err)
			}
			var objects []struct {
				Type string `json:"type"`
				Name string `json:"name"`
			}
			if err := json.Unmarshal(output, &objects); err != nil {
				t.Fatalf("decode objects %s: %v", output, err)
			}
			if len(objects) != tc.want {
				t.Fatalf("got %d objects from %s, want %d", len(objects), output, tc.want)
			}
			if tc.query != "" {
				for _, object := range objects {
					if !strings.Contains(strings.ToLower(object.Name), strings.ToLower(tc.query)) {
						t.Errorf("unexpected object %+v", object)
					}
				}
			}
		})
	}
}

func TestDBCommandsDoNotCreateMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.sqlite")
	for _, args := range [][]string{
		{"execute", "--database", path, "--sql", "SELECT 1"},
		{"execute", "--database", path, "--sql", "CREATE TABLE accidental (id INTEGER)", "--allow-write"},
		{"search-objects", "--database", path},
	} {
		if _, err := runDBCommand(t, args...); err == nil {
			t.Errorf("command %v succeeded for a missing database", args)
		}
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("command %v created the missing file", args)
		}
	}
}

func createDBHubFixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dbhub.sqlite")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.OpenReadWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		"CREATE TABLE task_records (id INTEGER PRIMARY KEY, label TEXT)",
		"CREATE VIEW task_summary AS SELECT id FROM task_records",
		"CREATE INDEX idx_task_records_label ON task_records(label)",
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func runDBCommand(t *testing.T, args ...string) ([]byte, error) {
	t.Helper()
	cmd := NewDBCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs(args)
	err := cmd.Execute()
	if err != nil && stderr.Len() > 0 {
		err = fmt.Errorf("%w: %s", err, stderr.String())
	}
	return stdout.Bytes(), err
}
