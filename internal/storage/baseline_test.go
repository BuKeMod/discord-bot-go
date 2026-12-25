package storage_test

import (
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
	status, err := storage.DatabaseStatus(path, map[string]int64{"core": 1, "Settings": 2, "Utility_remind": 1})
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

func TestBaselineDoesNotUpgradeExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	store, err := storage.OpenBaseline(path, remind.Migrations())
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	next := remind.Migrations()
	next.Steps = append(next.Steps, "CREATE TABLE future(id INTEGER)")
	if store, err = storage.OpenBaseline(path, next); err == nil {
		store.Close()
		t.Fatal("unexpected upgrade of an existing database")
	}
	store, err = storage.OpenBaseline(path, remind.Migrations())
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
}
