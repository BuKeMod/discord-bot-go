package main

import (
	"os"
	"path/filepath"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/storage"
	"strings"
	"testing"
)

func TestOwnerLimitsAndLegacyMigration(t *testing.T) {
	const a = "123456789012345678"
	const b = "223456789012345678"
	dir := t.TempDir()
	path := filepath.Join(dir, "bot.db")
	env := filepath.Join(dir, "fixture.env")
	load := func(extra string) (config.Config, error) {
		if err := os.WriteFile(env, []byte("DISCORD_TOKEN=secret-value\n"+extra), 0600); err != nil {
			t.Fatal(err)
		}
		return config.LoadFile(env)
	}
	for _, bad := range []string{"DISCORD_GUILD_ID=", "DISCORD_GUILD_IDD=" + a, "MULTI_GUILD=false", "GLOBAL_COMMANDS=false", "BOT_ALLOWED_GUILDS=" + a + ",", "BOT_DENIED_MODULES=" + a + ":ticktes", "BOT_DENIED_MODULE=" + b + ":party", "DISCORD_GUILD_ID=" + a + "\nBOT_ALLOWED_GUILDS=" + b} {
		if _, err := load(bad); err == nil || strings.Contains(err.Error(), "secret-value") {
			t.Fatal("unsafe validation", bad)
		}
	}
	ctx := t.Context()
	open := func(extra string) *storage.Store {
		cfg, err := load(extra)
		if err != nil {
			t.Fatal(err)
		}
		st, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		configureGuilds(st, cfg)
		return st
	}
	st := open("DISCORD_GUILD_ID=" + a + "\nMESSAGE_LOGS_ENABLED=true")
	if st.GuildAllowed(b) || !st.IsModuleEnabled(ctx, a, "ticket_transcripts") || !st.IsModuleEnabled(ctx, a, "message_logs") {
		t.Fatal("legacy settings lost")
	}
	if err := st.SetModuleEnabled(ctx, a, "message_logs", false); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 2; n++ {
		st = open("BOT_ALLOWED_GUILDS=" + a + "," + b + "\nBOT_DENIED_MODULES=" + a + ":party," + a + ":roles," + b + ":logs\nMESSAGE_LOGS_ENABLED=true")
		if st.GuildAllowed("foreign") || st.IsModuleEnabled(ctx, a, "message_logs") || st.IsModuleEnabled(ctx, b, "message_logs") {
			t.Fatal("limits bypassed")
		}
		if st.IsModuleEnabled(ctx, b, "ticket_transcripts") {
			t.Fatal("legacy ENV enabled transcripts in a newly invited guild")
		}
		if err := st.SetGuildModulesEnabled(ctx, a, true); err != nil {
			t.Fatal(err)
		}
		if st.IsModuleEnabled(ctx, a, "roles") || st.IsModuleEnabled(ctx, a, "party") || !st.IsModuleEnabled(ctx, b, "party") {
			t.Fatal("bulk bypassed limits")
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
