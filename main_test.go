package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/gorilla/websocket"
)

func TestGateDrainsAndRejects(t *testing.T) {
	g := newGate("shutdown-test", 1, 1)
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	g.run("fixture", func() { close(started); <-release; close(done) })
	<-started
	stopped := make(chan struct{})
	go func() { g.stop(); close(stopped) }()
	close(release)
	<-stopped
	select {
	case <-done:
	default:
		t.Fatal("shutdown did not drain handler")
	}
	if g.run("fixture", func() {}) {
		t.Fatal("accepted work after shutdown")
	}
}

func TestSyncCommandsRegistersExpectedScopeAndStartsGateway(t *testing.T) {
	for _, mode := range []string{"explicit", "first", "restart", "doctor", "no-ack"} {
		t.Run(mode, func(t *testing.T) { testGateway(t, mode) })
	}
}
func testGateway(t *testing.T, mode string) {
	freshDir(t)
	const guildID = "123456789012345678"
	commandPath := "/api/v10/applications/987654321098765432/guilds/" + guildID + "/commands"
	if mode == "first" {
		commandPath = "/api/v10/applications/987654321098765432/commands"
	}
	var gatewayStarted atomic.Bool
	doctor := mode == "doctor" || mode == "no-ack"
	registered := make(chan []discordgo.ApplicationCommand, 1)
	upgrader := websocket.Upgrader{}
	sendPing := make(chan struct{})
	pong := make(chan string, 1)
	oldAPI, oldHooks := discordgo.EndpointAPI, discordgo.EndpointWebhooks
	defer func() { discordgo.EndpointAPI, discordgo.EndpointWebhooks = oldAPI, oldHooks }()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if doctor && r.Method != "GET" {
			t.Error("doctor attempted a Discord write")
		}
		switch {
		case r.URL.Path == "/api/v10/applications/@me":
			io.WriteString(w, `{"flags":0}`)
		case r.URL.Path == "/api/v10/guilds/"+guildID:
			_, _ = io.WriteString(w, `{"id":"123456789012345678"}`)
		case r.URL.Path == "/api/v10/users/@me":
			_, _ = io.WriteString(w, `{"id":"987654321098765432","username":"test-bot"}`)
		case r.URL.Path == "/api/v10/gateway" || r.URL.Path == "/api/v10/gateway/bot":
			_ = json.NewEncoder(w).Encode(map[string]any{"url": "ws://" + r.Host + "/gateway", "shards": 1})
		case r.URL.Path == "/gateway/":
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			gatewayStarted.Store(true)
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			_ = conn.WriteJSON(map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 60000}})
			_, _, _ = conn.ReadMessage()
			_ = conn.WriteJSON(map[string]any{"op": 0, "s": 1, "t": "READY", "d": map[string]any{"v": 9, "user": map[string]string{"id": "987654321098765432", "username": "test-bot", "discriminator": "0001"}, "session_id": "test-session", "guilds": []any{}}})
			if doctor {
				var beat struct {
					Op int `json:"op"`
				}
				if err := conn.ReadJSON(&beat); err != nil || beat.Op != 1 {
					t.Errorf("expected heartbeat: %v", err)
					return
				}
				if mode == "doctor" {
					_ = conn.WriteJSON(map[string]any{"op": 11, "d": nil})
				}
				_, _, _ = conn.ReadMessage()
				return
			}
			select {
			case <-sendPing:
			case <-time.After(6 * time.Second):
				return
			}
			_ = conn.WriteJSON(map[string]any{"op": 0, "s": 2, "t": "INTERACTION_CREATE", "d": map[string]any{
				"id": "123", "type": 2, "application_id": "987654321098765432", "guild_id": guildID, "token": "fixture",
				"member": map[string]any{"user": map[string]string{"id": "456"}},
				"data":   map[string]any{"name": "ping", "type": 1},
			}})
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
			}
		case r.Method == "POST" && r.URL.Path == "/api/v10/interactions/123/fixture/callback":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "PATCH" && r.URL.Path == "/api/v10/webhooks/987654321098765432/fixture/messages/@original":
			var edit struct {
				Embeds []discordgo.MessageEmbed `json:"embeds"`
			}
			if err := json.NewDecoder(r.Body).Decode(&edit); err != nil || len(edit.Embeds) != 1 {
				http.Error(w, "invalid embed", 400)
				return
			}
			pong <- edit.Embeds[0].Title
			io.WriteString(w, "{}")
		case r.Method == http.MethodGet && r.URL.Path == commandPath:
			io.WriteString(w, "[]")
		case r.Method == http.MethodPut && r.URL.Path == commandPath:
			if !gatewayStarted.Load() {
				http.Error(w, "gateway has not started", http.StatusConflict)
				return
			}
			var body []discordgo.ApplicationCommand
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			registered <- body
			_ = json.NewEncoder(w).Encode(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	// Rewrite Discord REST calls to the local fake server; no request can reach Discord.
	discordgo.EndpointAPI = server.URL + "/api/v10/"
	discordgo.EndpointWebhooks = discordgo.EndpointAPI + "webhooks/"
	oldGuilds := discordgo.EndpointGuilds
	discordgo.EndpointGuilds = server.URL + "/api/v10/guilds/"
	defer func() { discordgo.EndpointGuilds = oldGuilds }()
	oldUsers, oldGateway, oldGatewayBot, oldApplications := discordgo.EndpointUsers, discordgo.EndpointGateway, discordgo.EndpointGatewayBot, discordgo.EndpointApplications
	discordgo.EndpointUsers = server.URL + "/api/v10/users/"
	discordgo.EndpointGateway = server.URL + "/api/v10/gateway"
	discordgo.EndpointGatewayBot = server.URL + "/api/v10/gateway/bot"
	discordgo.EndpointApplications = server.URL + "/api/v10/applications"
	defer func() {
		discordgo.EndpointUsers, discordgo.EndpointGateway, discordgo.EndpointGatewayBot, discordgo.EndpointApplications = oldUsers, oldGateway, oldGatewayBot, oldApplications
	}()
	dir := t.TempDir()
	config := filepath.Join(dir, "bot.env")
	dbPath := filepath.ToSlash(filepath.Join(dir, "bot.db"))
	if err := os.WriteFile(config, []byte("DISCORD_TOKEN=fake-token\nDISCORD_GUILD_ID="+guildID+"\nDB_PATH="+dbPath+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if doctor {
		if mode == "no-ack" {
			var stop context.CancelFunc
			ctx, stop = context.WithTimeout(ctx, 900*time.Millisecond)
			defer stop()
		}
		err := run(ctx, []string{"-doctor", "-env-file", config})
		if !gatewayStarted.Load() || (err == nil) != (mode == "doctor") {
			t.Fatal("unexpected diagnostic", mode, err)
		}
		if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
			t.Fatal("doctor created database")
		}
		return
	}
	done := make(chan error, 1)
	if mode == "restart" {
		if err := os.Rename(config, ".env"); err != nil {
			t.Fatal(err)
		}
	}
	go func() {
		if mode == "explicit" {
			done <- run(ctx, []string{"-env-file", config, "-sync-commands"})
			return
		}
		done <- runWithConsole(ctx, nil, true, func(_ context.Context, secret bool) (string, error) {
			if mode != "first" {
				return "", os.ErrInvalid
			}
			if secret {
				return "fake-token", nil
			}
			return "", os.ErrInvalid
		})
	}()
	select {
	case commands := <-registered:
		if len(commands) == 0 {
			t.Fatal("bulk overwrite had no commands")
		}
		foundPing := false
		for _, command := range commands {
			if command.Name == "ping" {
				foundPing = true
			}
		}
		if !foundPing {
			t.Fatalf("bulk overwrite did not include /ping: %#v", commands)
		}
	case err := <-done:
		t.Fatalf("run returned before registering commands: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for command registration")
	}
	close(sendPing)
	select {
	case title := <-pong:
		if title != "🏓 Pong!" {
			t.Fatal(title)
		}
		t.Log("Discord fixture replied", title)
	case <-time.After(5 * time.Second):
		t.Fatal("no /ping reply")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop after context cancellation")
	}
}
