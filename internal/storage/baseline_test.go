package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"

	remind "personal-discord-bot/features/utility_remind"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestBaselineNewFileWithParentTraversal(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	path := child + "/../bot.db"
	store, err := storage.OpenBaseline(path)
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	if _, err := os.Stat(filepath.Join(dir, "bot.db")); err != nil {
		t.Fatal(err)
	}
}

func TestGuildModuleVersionRejectsStaleChangeAndTracksRoundTrip(t *testing.T) {
	store, err := storage.OpenBaseline(filepath.Join(t.TempDir(), "modules.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	state, version, err := store.GetGuildModuleVersion(t.Context(), "guild", "tickets")
	if err != nil || !state || version != 0 {
		t.Fatalf("initial state = %v/%d, %v", state, version, err)
	}
	changed, version, err := store.SetModuleEnabledAtVersion(t.Context(), "guild", "tickets", false, 0)
	if err != nil || !changed || version != 1 {
		t.Fatalf("disable = %v/%d, %v", changed, version, err)
	}
	changed, version, err = store.SetModuleEnabledAtVersion(t.Context(), "guild", "tickets", true, 1)
	if err != nil || !changed || version != 2 {
		t.Fatalf("enable = %v/%d, %v", changed, version, err)
	}
	if _, _, err = store.SetModuleEnabledAtVersion(t.Context(), "guild", "tickets", false, 0); !errors.Is(err, storage.ErrStaleModuleVersion) {
		t.Fatalf("stale round-trip version was accepted: %v", err)
	}
	state, version, err = store.GetGuildModuleVersion(t.Context(), "guild", "tickets")
	if err != nil || !state || version != 2 {
		t.Fatalf("after stale write = %v/%d, %v", state, version, err)
	}
	changed, version, err = store.SetModuleEnabledAtVersion(t.Context(), "guild", "tickets", true, 2)
	if err != nil || changed || version != 2 {
		t.Fatalf("current target should be a no-op: %v/%d, %v", changed, version, err)
	}
}

func TestBaselineReminderRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	if runtime.GOOS != "windows" {
		path += "?baseline"
	}
	// This installed feature seeds the guild before Reminder is installed.
	settings := storage.Migrations{Module: "Settings", Steps: []string{
		"INSERT INTO guild_modules VALUES('guild','utility',1)",
		"UPDATE guild_modules SET enabled=0 WHERE guild='guild' AND module='utility'",
	}}
	open := func() *storage.Store {
		t.Helper()
		store, err := storage.OpenBaseline(path, remind.Migrations(), settings)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { store.Close() })
		return store
	}
	store := open()
	if enabled, err := store.ModuleEnabled(t.Context(), "guild", "utility"); err != nil || enabled {
		t.Fatalf("utility should start disabled: %v, %v", enabled, err)
	}
	status, err := storage.DatabaseStatus(path, map[string]int64{"core": 4, "Settings": 2, "Utility_remind": 1})
	if err != nil || !strings.Contains(status, `"Utility_remind" recorded=1 supported=1`) ||
		!strings.Contains(status, `"Settings" recorded=2 supported=2`) {
		t.Fatalf("before enabling: %s %v", status, err)
	}
	if err := store.SetModuleEnabled(t.Context(), "guild", "utility", true); err != nil {
		t.Fatal(err)
	}
	run := func(sub string, opts ...*discordgo.ApplicationCommandInteractionDataOption) string {
		t.Helper()
		cmd := remind.New(feature.Dependencies{Store: store}).Commands[0]
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID: "123", GuildID: "guild", Member: &discordgo.Member{User: &discordgo.User{ID: "user"}},
			Type: discordgo.InteractionApplicationCommand,
			Data: discordgo.ApplicationCommandInteractionData{Name: "remind", Options: []*discordgo.ApplicationCommandInteractionDataOption{
				{Name: sub, Type: discordgo.ApplicationCommandOptionSubCommand, Options: opts},
			}},
		}}
		reply, err := cmd.Execute(t.Context(), nil, i)
		if err != nil {
			t.Fatal(err)
		}
		return reply
	}
	run("add",
		&discordgo.ApplicationCommandInteractionDataOption{Name: "message", Type: discordgo.ApplicationCommandOptionString, Value: "call home"},
		&discordgo.ApplicationCommandInteractionDataOption{Name: "minutes", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(5)})
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store = open()
	if enabled, err := store.ModuleEnabled(t.Context(), "guild", "utility"); err != nil || !enabled {
		t.Fatalf("utility should stay enabled: %v, %v", enabled, err)
	}
	if got := run("list"); !strings.Contains(got, "call home") {
		t.Fatalf("after restart: %s", got)
	}
}

func TestBaselineRollsBackWholeInstallation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	last := storage.Migrations{Module: "Z", Steps: []string{
		`INSERT INTO guild_modules VALUES('guild','utility',1);
		INSERT INTO utility_remind_jobs(id,guild,user,message,due,next_attempt)
			VALUES('123','guild','user','call home',10,10);`,
		`INSERT INTO missing_table VALUES(1)`,
	}}
	store, err := storage.OpenBaseline(path, last, remind.Migrations())
	if store != nil {
		store.Close()
		t.Fatal("returned a store after a failed migration")
	}
	if err == nil || !strings.Contains(err.Error(), "Z version 2") || !strings.Contains(err.Error(), "missing_table") {
		t.Fatalf("did not reach the last step: %v", err)
	}
	// Empty requires user_version zero and no schema objects, including history.
	if status, err := storage.DatabaseStatus(path, nil); err != nil || status != "empty" {
		t.Fatalf("after rollback: %s %v", status, err)
	}
}

func TestBaselineRejectsDuplicateOwnerOnRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	store, err := storage.OpenBaseline(path, remind.Migrations())
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	for _, owner := range []string{"core", "Utility_remind"} {
		duplicate := storage.Migrations{Module: owner, Steps: []string{"SELECT 1"}}
		store, err = storage.OpenBaseline(path, remind.Migrations(), duplicate)
		if store != nil {
			store.Close()
		}
		if err == nil || !strings.Contains(err.Error(), owner) {
			t.Errorf("duplicate owner %q: %v", owner, err)
		}
	}
}

func TestUpgradeSnapshotsExistingDatabaseAndPreservesData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	store, err := storage.OpenBaseline(path, remind.Migrations())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SQL().Exec("INSERT INTO guild_modules VALUES('g','tickets',1)"); err != nil {
		t.Fatal(err)
	}
	store.Close()
	next := remind.Migrations()
	next.Steps = append(next.Steps, "UPDATE guild_modules SET enabled=0")
	store, err = storage.OpenBaseline(path, next)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if on, err := store.ModuleEnabled(t.Context(), "g", "tickets"); err != nil || on {
		t.Fatalf("after migration: %v %v", on, err)
	}
	snapshots, err := filepath.Glob(path + ".pre-migration-*.bak")
	if err != nil || len(snapshots) != 1 {
		t.Fatalf("snapshots: %v %v", snapshots, err)
	}
	restored := filepath.Join(t.TempDir(), "restored.db")
	if err := storage.RestoreDatabase(snapshots[0], restored); err != nil {
		t.Fatal(err)
	}
	old, err := storage.OpenBaseline(restored, remind.Migrations())
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if on, err := old.ModuleEnabled(t.Context(), "g", "tickets"); err != nil || !on {
		t.Fatalf("before migration: %v %v", on, err)
	}
}

func TestOpenDoesNotMigrateWhenSnapshotIntegrityCheckFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	store, err := storage.OpenBaseline(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.SQL().Exec("PRAGMA ignore_check_constraints=ON; CREATE TABLE invalid(x INTEGER CHECK(x>0)); INSERT INTO invalid VALUES(-1)")
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	if store, err := storage.Open(path); err == nil {
		store.Close()
		t.Fatal("migrated despite broken snapshot source")
	} else if !strings.Contains(err.Error(), "integrity check") {
		t.Fatal(err)
	}
	status, err := storage.InstalledDatabaseStatus(path)
	if err != nil || status != "supported (user_version=1)\n\"core\" recorded=4 supported=4" {
		t.Fatalf("after failed backup: %s %v", status, err)
	}
}

func TestUpgradeRollsBackEarlierOwnerDataSchemaAndHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetModuleEnabled(t.Context(), "g", "tickets", true); err != nil {
		t.Fatal(err)
	}
	store.Close()
	next := remind.Migrations()
	next.Steps = append(next.Steps, "UPDATE guild_modules SET enabled=0; CREATE TABLE extra(id INTEGER)")
	broken := storage.Migrations{Module: "Z", Steps: []string{"INSERT INTO missing_table VALUES(1)"}}
	if store, err := storage.OpenBaseline(path, broken, next); err == nil {
		store.Close()
		t.Fatal("ignored failed migration")
	} else if !strings.Contains(err.Error(), "Z version 1") {
		t.Fatal(err)
	}
	store, err = storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if on, err := store.ModuleEnabled(t.Context(), "g", "tickets"); err != nil || !on {
		t.Fatalf("lost ticket setting: %v %v", on, err)
	}
	if _, err = store.SQL().Exec("CREATE TABLE extra(id INTEGER)"); err != nil {
		t.Fatalf("schema not rolled back: %v", err)
	}
}
