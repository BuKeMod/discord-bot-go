package config

import (
	"os"
	"testing"
)

func TestLogAndTicketSettingsIndependentOfRoles(t *testing.T) {
	values := map[string]string{
		"DISCORD_TOKEN": "fixture", "DISCORD_GUILD_ID": "123456789012345678",
		"MEMBER_LOGS_ENABLED": "true", "MESSAGE_LOGS_ENABLED": "true", "TICKET_TRANSCRIPTS_ENABLED": "true",
	}
	cfg, err := parse(func(key string) string { return values[key] })
	if err != nil || !cfg.MemberLogsEnabled || !cfg.MessageLogsEnabled || !cfg.TicketTranscriptsEnabled || cfg.RolesEnabled {
		t.Fatal("unexpected flag parsing", err)
	}
}

func TestLoad(t *testing.T) {
	t.Setenv("DISCORD_TOKEN", "test-token")
	t.Setenv("DISCORD_GUILD_ID", "123456789012345678")
	t.Setenv("DB_PATH", "test.db")
	t.Setenv("WELCOME_ENABLED", "false")
	c, err := Load()
	if err != nil || c.WelcomeEnabled {
		t.Fatal(c, err)
	}
	t.Setenv("WELCOME_ENABLED", "invalid")
	if _, err = Load(); err == nil {
		t.Fatal("invalid boolean accepted")
	}
	t.Setenv("WELCOME_ENABLED", "true")
	c, err = Load()
	if err != nil || !c.WelcomeEnabled {
		t.Fatal(c, err)
	}
	t.Setenv("DISCORD_GUILD_ID", "not-an-id")
	if _, err = Load(); err == nil {
		t.Fatal("invalid guild accepted")
	}
	t.Setenv("DISCORD_GUILD_ID", "123456789012345678")
	t.Setenv("DISCORD_TOKEN", "")
	if _, err = Load(); err == nil {
		t.Fatal("missing token accepted")
	}
	t.Setenv("DISCORD_TOKEN", "test-token")
	t.Setenv("GLOBAL_COMMANDS", "true")
	t.Setenv("BOT_STATUS", "Playing game")
	c, err = Load()
	if err != nil || !c.GlobalCommands || c.BotStatus != "Playing game" {
		t.Fatalf("unexpected global/status: %+v %v", c, err)
	}

	t.Setenv("MULTI_GUILD", "true")
	t.Setenv("DISCORD_GUILD_ID", "")
	c, err = Load()
	if err != nil || !c.MultiGuild || !c.GlobalCommands {
		t.Fatalf("expected multi-guild to succeed without guild ID, got: %+v %v", c, err)
	}
}

func TestSetupPreservesReadOnlyFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("BOT_STATUS=old"), 0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(".env", 0600)
	if _, _, err := PrepareSetup("new", "123456789012345678"); err == nil {
		t.Fatal("accepted read-only file")
	}
	if data, err := os.ReadFile(".env"); err != nil || string(data) != "BOT_STATUS=old" {
		t.Fatal("changed file")
	}
}
