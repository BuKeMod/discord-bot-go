package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRetiredScopeFileRejectedWithoutRewritingIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	legacy := "DISCORD_TOKEN=fixture\nDISCORD_GUILD_ID=123456789012345678\nDB_PATH=legacy.db\nWELCOME_ENABLED=true\nTICKET_TRANSCRIPT_ENABLED=true\n"
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), "DISCORD_GUILD_ID") {
		t.Fatalf("expected retired scope key to stop startup, got %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != legacy {
		t.Fatal("environment file was modified", err)
	}
}

func TestLogAndTicketSettingsIndependentOfRoles(t *testing.T) {
	values := map[string]string{
		"DISCORD_TOKEN":       "fixture",
		"MEMBER_LOGS_ENABLED": "true", "MESSAGE_LOGS_ENABLED": "true", "TICKET_TRANSCRIPTS_ENABLED": "true",
	}
	cfg, err := parseFileValues(values)
	if err != nil || !cfg.MemberLogsEnabled || !cfg.MessageLogsEnabled || !cfg.TicketTranscriptsEnabled || cfg.RolesEnabled {
		t.Fatal("unexpected flag parsing", err)
	}
}

func TestLoad(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, key := range []string{"DISCORD_GUILD_ID", "MULTI_GUILD", "BOT_ALLOWED_GUILDS"} {
		_ = os.Unsetenv(key)
	}
	t.Setenv("DISCORD_TOKEN", "test-token")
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

	c, err = Load()
	if err != nil || !c.GlobalCommands {
		t.Fatalf("expected public multi-guild defaults, got: %+v %v", c, err)
	}
}

func TestPublicTokenOnlyConfigurationAndRetiredKeys(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("DISCORD_TOKEN", "test-token")
	for _, key := range []string{"DISCORD_GUILD_ID", "MULTI_GUILD", "BOT_ALLOWED_GUILDS"} {
		t.Run(key, func(t *testing.T) {
			old, had := os.LookupEnv(key)
			_ = os.Unsetenv(key)
			t.Cleanup(func() {
				if had {
					_ = os.Setenv(key, old)
				} else {
					_ = os.Unsetenv(key)
				}
			})
			if _, err := Load(); err != nil {
				t.Fatal(err)
			}
			for _, value := range []string{"", " ", "legacy-value"} {
				_ = os.Setenv(key, value)
				if _, err := Load(); err == nil || !strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "remove") {
					t.Fatalf("expected remediation error for %s=%q, got %v", key, value, err)
				}
			}
		})
	}
	_ = os.Unsetenv("DISCORD_GUILD_ID")
	_ = os.Unsetenv("MULTI_GUILD")
	_ = os.Unsetenv("BOT_ALLOWED_GUILDS")
	c, err := Load()
	if err != nil || !c.GlobalCommands {
		t.Fatalf("token-only configuration should serve every guild: %+v %v", c, err)
	}

	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("DISCORD_TOKEN=test-token\nBOT_ALLOWED_GUILDS=123456789012345678\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), "BOT_ALLOWED_GUILDS") || !strings.Contains(err.Error(), "remove") {
		t.Fatalf("expected selected file remediation error, got %v", err)
	}
}

func TestDeniedModulesPresenceRejectedInEnvironmentAndSelectedFile(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("DISCORD_TOKEN", "test-token")
	for _, value := range []string{"", "   ", "123456789012345678:welcome"} {
		t.Setenv("BOT_DENIED_MODULES", value)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "BOT_DENIED_MODULES") || !strings.Contains(err.Error(), "policy set") {
			t.Fatalf("environment presence %q should stop startup with migration steps: %v", value, err)
		}
	}
	_ = os.Unsetenv("BOT_DENIED_MODULES")
	path := filepath.Join(t.TempDir(), "selected.env")
	for _, value := range []string{"", "   ", "123456789012345678:welcome"} {
		if err := os.WriteFile(path, []byte("DISCORD_TOKEN=test-token\nBOT_DENIED_MODULES="+value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), "BOT_DENIED_MODULES") || !strings.Contains(err.Error(), "policy list") {
			t.Fatalf("file presence %q should stop startup with migration steps: %v", value, err)
		}
	}
}

func TestSetupDoesNotRewriteRetiredScopeKeys(t *testing.T) {
	t.Chdir(t.TempDir())
	original := "DISCORD_TOKEN=old\nMULTI_GUILD=\nBOT_STATUS=Playing game\n"
	if err := os.WriteFile(".env", []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PrepareTokenSetup("new-token"); err == nil || !strings.Contains(err.Error(), "MULTI_GUILD") || !strings.Contains(err.Error(), "remove") {
		t.Fatalf("expected retired key remediation, got %v", err)
	}
	got, err := os.ReadFile(".env")
	if err != nil || string(got) != original {
		t.Fatalf("setup changed retired config: %q, %v", got, err)
	}
}

func TestSetupPreservesReadOnlyFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("BOT_STATUS=old"), 0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(".env", 0600)
	if _, _, err := PrepareTokenSetup("new"); err == nil {
		t.Fatal("accepted read-only file")
	}
	if data, err := os.ReadFile(".env"); err != nil || string(data) != "BOT_STATUS=old" {
		t.Fatal("changed file")
	}
}
