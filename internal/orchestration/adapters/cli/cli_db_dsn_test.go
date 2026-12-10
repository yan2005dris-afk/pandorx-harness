package cli

import "testing"

func TestDBCommandsResolveDSN(t *testing.T) {
	t.Setenv("PANDORX_DB_DSN", "postgres://env-user:fake-secret-463@127.0.0.1:5432/env-db")
	path := createDBHubFixture(t)
	cases := []struct {
		name, wantErr string
		args          []string
	}{
		{name: "execute database", args: []string{"execute", "--database", path, "--sql", "SELECT 1"}},
		{name: "search database", args: []string{"search-objects", "--database", path}},
		{name: "execute postgres DSN", args: []string{"execute", "--dsn", "postgres://user:fake-secret-463@127.0.0.1:1/db", "--sql", "SELECT 1"}, wantErr: "db execute: database DSNs are not supported by pandorx db; use DBHub for external database engines"},
		{name: "execute postgresql DSN", args: []string{"execute", "--dsn", "postgresql://user:fake-secret-463@127.0.0.1:1/db", "--sql", "SELECT 1"}, wantErr: "db execute: database DSNs are not supported by pandorx db; use DBHub for external database engines"},
		{name: "search postgres DSN", args: []string{"search-objects", "--dsn", "postgres://user:fake-secret-463@127.0.0.1:1/db"}, wantErr: "db search-objects: database DSNs are not supported by pandorx db; use DBHub for external database engines"},
		{name: "search postgresql DSN", args: []string{"search-objects", "--dsn", "postgresql://user:fake-secret-463@127.0.0.1:1/db"}, wantErr: "db search-objects: database DSNs are not supported by pandorx db; use DBHub for external database engines"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runDBCommand(t, tc.args...)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("command failed with PANDORX_DB_DSN set: %v", err)
				}
				return
			}
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
