package storage_test

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"personal-discord-bot/features"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestOpenInstallsCatalogBeforeFeatureStartAndRestarts(t *testing.T) {
	registry, err := features.New(feature.Dependencies{})
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{"core": "guild_modules", "ticket": "ticket_openings", "welcome": "welcome", "Mod_actions": "warns", "Voice_activity": "voice_activity", "Utility_party": "utility_parties", "Utility_remind": "utility_remind_jobs"}
	path := filepath.Join(t.TempDir(), "nested", "bot.db")
	for range 2 {
		store, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		for owner, table := range expected {
			if _, ok := registry.LookupFeature(owner); !ok && owner != "core" {
				t.Fatalf("unregistered schema owner %s", owner)
			}
			var version int
			if err := store.SQL().QueryRow("SELECT version FROM schema_migrations WHERE module=?", owner).Scan(&version); err != nil || version != 1 {
				t.Fatalf("%s version=%d %v", owner, version, err)
			}
			if _, err := store.SQL().Exec("SELECT 1 FROM " + table + " LIMIT 0"); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if backups, _ := filepath.Glob(path + ".pre-migration-*"); len(backups) != 0 {
		t.Fatalf("unexpected snapshots %v", backups)
	}
}

func TestOpenRejectsIncompatibleDatabaseBeforeWriting(t *testing.T) {
	legacy, err := os.ReadFile(filepath.Join("..", "..", "features", "utility_ticket", "testdata", "v1.0.0.sql"))
	if err != nil {
		t.Fatal(err)
	}
	const history = "PRAGMA user_version=1; CREATE TABLE schema_migrations(module TEXT,version INTEGER, PRIMARY KEY(module,version)); INSERT INTO schema_migrations VALUES('core',1),('core',2);"
	for name, fixture := range map[string]string{
		"legacy v1.0.0":      string(legacy),
		"legacy unversioned": "CREATE TABLE old(data)",
		"legacy collision":   "PRAGMA user_version=1; CREATE TABLE guild_modules(data)",
		"core":               history + "INSERT INTO schema_migrations VALUES('core',5)",
		"ticket":             history + "INSERT INTO schema_migrations VALUES('ticket',1),('ticket',2),('ticket',3),('ticket',4)",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bot.db")
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(fixture); err != nil {
				t.Fatal(err)
			}
			db.Close()
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			store, err := storage.Open(path)
			if store != nil {
				store.Close()
				t.Fatal("incompatible database accepted")
			}
			if err == nil || !strings.Contains(err.Error(), strings.Fields(name)[0]) {
				t.Fatalf("wrong diagnostic: %v", err)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("source changed: %v", err)
			}
			if backups, _ := filepath.Glob(path + ".pre-migration-*"); len(backups) != 0 {
				t.Fatalf("unexpected snapshots %v", backups)
			}
		})
	}
}
