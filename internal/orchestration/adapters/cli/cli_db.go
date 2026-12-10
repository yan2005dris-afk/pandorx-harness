package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

type dbQueryResult struct {
	Columns      []string `json:"columns"`
	Rows         [][]any  `json:"rows"`
	RowsAffected *int64   `json:"rows_affected,omitempty"`
	Truncated    bool     `json:"truncated,omitempty"`
}

type dbObject struct {
	Type       string `json:"type"`
	Name       string `json:"name"`
	Definition string `json:"definition,omitempty"`
}

func NewDBCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "db", Short: "Execute SQL and inspect database objects in SQLite"}
	cmd.AddCommand(newDBExecuteCmd(), newDBSearchObjectsCmd())
	return cmd
}

func newDBExecuteCmd() *cobra.Command {
	var database, dsn, statement string
	var allowWrite bool
	var maxRows int
	cmd := &cobra.Command{
		Use:   "execute",
		Short: "Execute one SQL statement against an existing SQLite database",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if maxRows < 1 || maxRows > 10000 {
				return fmt.Errorf("db execute: --max-rows must be between 1 and 10000")
			}
			if strings.TrimSpace(statement) == "" {
				return fmt.Errorf("db execute: --sql is required")
			}
			target, err := resolveDBTarget(database, dsn)
			if err != nil {
				return fmt.Errorf("db execute: %w", err)
			}
			readOnly, returnsRows := sqlStatementInfo(statement)
			if !readOnly && !allowWrite {
				return fmt.Errorf("db execute: modifying SQL requires --allow-write")
			}
			var db *platsqlite.DB
			if allowWrite {
				db, err = platsqlite.OpenReadWrite(target)
			} else {
				db, err = platsqlite.OpenReadOnly(target)
			}
			if err != nil {
				return fmt.Errorf("db execute: %w", err)
			}
			defer db.Close()
			if !readOnly && !returnsRows {
				result, err := db.ExecContext(cmd.Context(), statement)
				if err != nil {
					return fmt.Errorf("db execute: %w", err)
				}
				count, err := result.RowsAffected()
				if err != nil {
					return fmt.Errorf("db execute: rows affected: %w", err)
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
					RowsAffected int64 `json:"rows_affected"`
				}{count})
			}
			return encodeDBQuery(cmd, db, statement, maxRows, !readOnly && returnsRows)
		},
	}
	cmd.Flags().StringVar(&database, "database", "", "path to an existing SQLite database")
	cmd.Flags().StringVar(&dsn, "dsn", "", "unsupported; use DBHub for external database engines")
	cmd.Flags().StringVar(&statement, "sql", "", "one SQL statement to execute")
	cmd.Flags().BoolVar(&allowWrite, "allow-write", false, "allow modifying SQL against the existing database")
	cmd.Flags().IntVar(&maxRows, "max-rows", 1000, "maximum rows returned by a query (1-10000)")
	_ = cmd.MarkFlagRequired("sql")
	return cmd
}

func newDBSearchObjectsCmd() *cobra.Command {
	var database, dsn, query string
	cmd := &cobra.Command{
		Use:   "search-objects",
		Short: "Search tables, views, indexes and triggers in an existing SQLite database",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			target, err := resolveDBTarget(database, dsn)
			if err != nil {
				return fmt.Errorf("db search-objects: %w", err)
			}
			db, err := platsqlite.OpenReadOnly(target)
			if err != nil {
				return fmt.Errorf("db search-objects: %w", err)
			}
			defer db.Close()
			rows, err := db.QueryContext(cmd.Context(), `
SELECT type, name, COALESCE(sql, '')
FROM sqlite_schema
WHERE type IN ('table', 'view', 'index', 'trigger')
  AND name NOT LIKE 'sqlite_%'
  AND (? = '' OR instr(lower(name || ' ' || COALESCE(sql, '')), lower(?)) > 0)
ORDER BY type, name`, query, query)
			if err != nil {
				return fmt.Errorf("db search-objects: %w", err)
			}
			defer rows.Close()
			objects := []dbObject{}
			for rows.Next() {
				var object dbObject
				if err := rows.Scan(&object.Type, &object.Name, &object.Definition); err != nil {
					return fmt.Errorf("db search-objects: scan object: %w", err)
				}
				objects = append(objects, object)
			}
			if err := rows.Err(); err != nil {
				return fmt.Errorf("db search-objects: read objects: %w", err)
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(objects)
		},
	}
	cmd.Flags().StringVar(&database, "database", "", "path to an existing SQLite database")
	cmd.Flags().StringVar(&dsn, "dsn", "", "unsupported; use DBHub for external database engines")
	cmd.Flags().StringVar(&query, "query", "", "case-insensitive text to search in object names and definitions")
	return cmd
}

func resolveDBTarget(database, dsnFlag string) (string, error) {
	dsn := strings.TrimSpace(dsnFlag)
	if database != "" && dsn != "" {
		return "", fmt.Errorf("--database and --dsn are mutually exclusive")
	}
	if database != "" {
		return database, nil
	}
	if dsn != "" {
		return "", fmt.Errorf("database DSNs are not supported by pandorx db; use DBHub for external database engines")
	}
	return "", fmt.Errorf("--database is required")
}

func encodeDBQuery(cmd *cobra.Command, db *platsqlite.DB, statement string, maxRows int, reportRowsAffected bool) error {
	rows, err := db.QueryContext(cmd.Context(), statement)
	if err != nil {
		return fmt.Errorf("db execute: %w", err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return fmt.Errorf("db execute: columns: %w", err)
	}
	result := dbQueryResult{Columns: columns, Rows: [][]any{}}
	if reportRowsAffected {
		result.RowsAffected = new(int64)
	}
	for rows.Next() {
		if len(result.Rows) == maxRows && !reportRowsAffected {
			result.Truncated = true
			break
		}
		values := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return fmt.Errorf("db execute: scan row: %w", err)
		}
		for i, value := range values {
			if raw, ok := value.([]byte); ok {
				values[i] = string(raw)
			}
		}
		if reportRowsAffected {
			*result.RowsAffected++
		}
		if len(result.Rows) < maxRows {
			result.Rows = append(result.Rows, values)
		} else {
			result.Truncated = true
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("db execute: read rows: %w", err)
	}
	return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
}

func sqlStatementInfo(statement string) (readOnly, returnsRows bool) {
	verb := ""
	depth := 0
	firstWord := ""
	for i := 0; i < len(statement); {
		switch {
		case statement[i] == '-' && i+1 < len(statement) && statement[i+1] == '-':
			for i < len(statement) && statement[i] != '\n' {
				i++
			}
		case statement[i] == '/' && i+1 < len(statement) && statement[i+1] == '*':
			i += 2
			for i+1 < len(statement) && !(statement[i] == '*' && statement[i+1] == '/') {
				i++
			}
			if i+1 < len(statement) {
				i += 2
			}
		case statement[i] == '\'' || statement[i] == '"' || statement[i] == '`' || statement[i] == '[':
			quote := statement[i]
			closeQuote := quote
			if quote == '[' {
				closeQuote = ']'
			}
			for i++; i < len(statement); i++ {
				if statement[i] == closeQuote {
					if i+1 < len(statement) && statement[i+1] == closeQuote {
						i++
						continue
					}
					i++
					break
				}
			}
		case statement[i] == '(':
			depth++
			i++
		case statement[i] == ')':
			if depth > 0 {
				depth--
			}
			i++
		case isSQLWordStart(statement[i]):
			start := i
			for i < len(statement) && (isSQLWordStart(statement[i]) || statement[i] >= '0' && statement[i] <= '9') {
				i++
			}
			if depth == 0 {
				word := strings.ToUpper(statement[start:i])
				if firstWord == "" {
					firstWord = word
					if word != "WITH" {
						verb = word
					}
				} else if firstWord == "WITH" && verb == "" {
					switch word {
					case "SELECT", "INSERT", "UPDATE", "DELETE", "REPLACE", "VALUES":
						verb = word
					}
				}
				if word == "RETURNING" && strings.Contains(" INSERT UPDATE DELETE REPLACE ", " "+verb+" ") {
					returnsRows = true
				}
			}
		default:
			i++
		}
	}
	return strings.Contains(" SELECT VALUES PRAGMA EXPLAIN ", " "+verb+" "), returnsRows
}

func isSQLWordStart(value byte) bool {
	return value == '_' || value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}
