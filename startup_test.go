package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/config"
)

const testGuild = "123456789012345678"

func freshDir(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	for _, k := range []string{"DISCORD_TOKEN", "DISCORD_GUILD_ID", "MULTI_GUILD", "DB_PATH", "GLOBAL_COMMANDS", "NOTIFY_SOCKET"} {
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInteractiveSetupAndDoctor(t *testing.T) {
	freshDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("unexpected %s", r.Method)
		}
		if r.Header.Get("Authorization") == "Bot rejected-secret" {
			http.Error(w, "rejected-secret", 401)
			return
		}
		switch r.URL.Path {
		case "/applications/@me":
			io.WriteString(w, `{"flags":0}`)
		case "/users/@me":
			io.WriteString(w, `{"id":"987654321098765432","username":"test"}`)
		case "/guilds/" + testGuild:
			io.WriteString(w, `{"id":"123456789012345678"}`)
		default:
			http.Error(w, "new-secret", 403)
		}
	}))
	defer server.Close()
	apps := discordgo.EndpointApplications
	discordgo.EndpointApplications = server.URL + "/applications"
	defer func() { discordgo.EndpointApplications = apps }()
	users, guilds := discordgo.EndpointUsers, discordgo.EndpointGuilds
	discordgo.EndpointUsers, discordgo.EndpointGuilds = server.URL+"/users/", server.URL+"/guilds/"
	defer func() { discordgo.EndpointUsers, discordgo.EndpointGuilds = users, guilds }()
	ctx := t.Context()
	expectNoPrompt := func(context.Context, bool) (string, error) { t.Fatal("unexpected prompt"); return "", nil }
	if err := runWithConsole(ctx, nil, false, expectNoPrompt); !errors.Is(err, config.ErrCredentials) {
		t.Fatal(err)
	}
	if err := runWithConsole(ctx, []string{"-version"}, true, expectNoPrompt); err != nil {
		t.Fatal(err)
	}
	calls := 0
	if err := runWithConsole(ctx, []string{"-setup"}, true, func(_ context.Context, secret bool) (string, error) {
		calls++
		if !secret || calls > 1 {
			t.Fatal("new setup must only ask for the token")
		}
		return "first-token", nil
	}); err != nil {
		t.Fatal(err)
	}
	if c, err := config.Load(); err != nil || !c.MultiGuild || !c.GlobalCommands || c.GuildID != "" || calls != 1 {
		t.Fatalf("new install scope, err=%v", err)
	}
	original := "DISCORD_TOKEN=old-secret\nDISCORD_GUILD_ID=" + testGuild + "\n# settings\nBOT_STATUS=Playing game\n"
	if err := os.WriteFile(".env", []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		token string
		ok    bool
	}{
		{"rejected-secret", false}, {"", false}, {"new-secret", true},
	} {
		read := func(_ context.Context, secret bool) (string, error) {
			if !secret {
				t.Fatal("changing token must preserve legacy guild")
			}
			if tc.token == "" {
				return "", context.Canceled
			}
			return tc.token, nil
		}
		err := runWithConsole(ctx, []string{"-setup"}, true, read)
		if (err == nil) != tc.ok || err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("setup outcome %v", err)
		}
		data, err := os.ReadFile(".env")
		if err != nil || !tc.ok && string(data) != original || tc.ok && string(data) != strings.Replace(original, "old-secret", "new-secret", 1) {
			t.Fatal("unexpected config changes")
		}
	}
	if err := runWithConsole(ctx, []string{"-check"}, true, expectNoPrompt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("data/bot.db"); !os.IsNotExist(err) {
		t.Fatal("database created")
	}
	if err := checkDatabase("."); err == nil {
		t.Fatal("accepted directory as SQLite file")
	}
	if err := os.WriteFile(".env", []byte("broken! new-secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runWithConsole(ctx, []string{"-check"}, true, expectNoPrompt); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("unsafe syntax error")
	}
}

func TestDiscordCapabilitiesAreNotGuildPreferences(t *testing.T) {
	for _, tc := range []struct {
		body             string
		members, content bool
	}{
		{`{"flags":32768}`, true, false}, {`{"flags":524288}`, false, true}, {`{"flags":278528}`, true, true}, {`{"flags":0}`, false, false}, {"broken", false, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/applications/@me" || r.Method != "GET" {
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			apps := discordgo.EndpointApplications
			discordgo.EndpointApplications = server.URL + "/applications"
			defer func() { discordgo.EndpointApplications = apps }()
			session, _ := discordgo.New("Bot fixture")
			c := runtimeConfig(t.Context(), session, config.Config{WelcomeEnabled: true, MessageLogsEnabled: true})
			if c.WelcomeEnabled != tc.members || c.MemberLogsEnabled != tc.members || c.TicketTranscriptsEnabled != tc.content || c.MessageLogsEnabled != tc.content {
				t.Fatal("incorrect intents")
			}
		})
	}
}
