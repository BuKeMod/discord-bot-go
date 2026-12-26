package main

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDatabaseStatusMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	err := launch(t.Context(), []string{"status", "-db", path})
	if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), path) {
		t.Fatalf("expected missing database path, got %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("status created a database: %v", err)
	}
}

func TestDatabaseStatus(t *testing.T) {
	const baseline = `PRAGMA user_version=1;
 CREATE TABLE schema_migrations(module TEXT NOT NULL,version INTEGER NOT NULL,PRIMARY KEY(module,version));
	 INSERT INTO schema_migrations VALUES('core',1),('core',2),('core',3),('core',4);`
	for _, tc := range []struct {
		name, schema string
		blocked      bool
		want         []string
	}{
		{"empty", "PRAGMA user_version=0", false, []string{"empty"}},
		{"reinstalled feature", baseline + "INSERT INTO schema_migrations VALUES('Utility_remind',1),('Utility_remind',2)", true, []string{"newer", "Utility_remind", "recorded=2", "supported=1", "upgrade"}},
		{"absent feature", baseline + "INSERT INTO schema_migrations VALUES('removed',3)", false, []string{"supported", "removed", "recorded=3", "not installed"}},
		{"future generation", baseline + "PRAGMA user_version=2; INSERT INTO schema_migrations VALUES('core',5),('Utility_remind',2)", true, []string{"newer", "user_version=2", "restore", "core", "Utility_remind", "recorded=5", "supported=4"}},
		{"supported", baseline, false, []string{"supported", "core", "recorded=4", "supported=4"}},
		{"newer core", baseline + "INSERT INTO schema_migrations VALUES('core',5)", true, []string{"newer", "core", "recorded=5", "supported=4", "restore"}},
		{"no core", baseline + "DELETE FROM schema_migrations", true, []string{"core", "backup"}},
		{"invalid earlier version", baseline + "INSERT INTO schema_migrations VALUES('core',-1)", true, []string{"invalid", "core", "backup"}},
		{"missing version", "PRAGMA user_version=1; CREATE TABLE schema_migrations(module TEXT NOT NULL,version INTEGER NOT NULL,PRIMARY KEY(module,version)); INSERT INTO schema_migrations VALUES('core',2);", true, []string{"incomplete", "core", "recorded=2", "backup"}},
		{"legacy collision", "PRAGMA user_version=1; CREATE TABLE old(data)", true, []string{"legacy", "user_version=1", "backup"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "source.db")
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(tc.schema); err != nil {
				db.Close()
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			err = databaseStatus([]string{"-db", path}, &output)
			if (err != nil) != tc.blocked {
				t.Fatalf("unexpected result: %v, %s", err, output.String())
			}
			if err != nil {
				output.WriteString(err.Error())
			}
			for _, want := range tc.want {
				if !strings.Contains(output.String(), want) {
					t.Errorf("missing %q in %q", want, output.String())
				}
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("source changed: %v", err)
			}
		})
	}
}
