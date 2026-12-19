package commands

import (
	"encoding/json"
	"github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"path/filepath"
	"personal-discord-bot/features"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestRegisterScopes(t *testing.T) {
	for _, clear := range []bool{false, true} {
		s, _ := discordgo.New("Bot test")
		paths := []string{}
		s.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			paths = append(paths, r.URL.Path)
			if r.Method == "GET" {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("[]"))}, nil
			}
			if r.Method != "PUT" {
				t.Fatal("expected bulk replacement")
			}
			b, _ := io.ReadAll(r.Body)
			var defs []*discordgo.ApplicationCommand
			if err := json.Unmarshal(b, &defs); err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, def := range defs {
				if seen[def.Name] {
					t.Fatal("duplicate command", def.Name)
				}
				seen[def.Name] = true
			}
			if len(defs) > 0 && (!seen["role"] || !seen["roleconfig"]) {
				t.Fatal("missing guild-controlled roles")
			}

			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("[]"))}, nil
		})}
		registry, buildErr := features.New(feature.Dependencies{})
		if buildErr != nil {
			t.Fatal(buildErr)
		}
		if err := Sync(s, "app", "guild", registry, SyncOptions{ClearGlobal: clear}); err != nil {
			t.Fatal(err)
		}
		want := 2
		if clear {
			want = 3
		}
		if len(paths) != want {
			t.Fatal(paths)
		}
		if !strings.HasSuffix(paths[0], "/applications/app/guilds/guild/commands") {
			t.Fatal(paths)
		}
		if clear && !strings.HasSuffix(paths[1], "/applications/app/commands") {
			t.Fatal(paths)
		}
	}
}
func TestDisabledRolesFailClosed(t *testing.T) {
	registry, err := features.New(feature.Dependencies{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(filepath.Join(t.TempDir(), "roles.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, name := range []string{"role", "roleconfig"} {
		if group := registry.CommandGroup(name); group != "roles" || store.IsModuleEnabled(t.Context(), "g", group) {
			t.Fatal("role must be disabled by default", name)
		}
	}
	enabled, err := features.New(feature.Dependencies{Config: config.Config{RolesEnabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(enabled.Definitions()) != len(registry.Definitions()) {
		t.Fatal("unexpected command count")
	}
}

func TestRegisterGlobal(t *testing.T) {
	s, _ := discordgo.New("Bot test")
	paths := []string{}
	s.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.Path)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("[]"))}, nil
	})}
	registry, err := features.New(feature.Dependencies{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Sync(s, "app", "guild", registry, SyncOptions{Global: true}); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("expected 2 calls (global read and update), got %d: %v", len(paths), paths)
	}
	if !strings.HasSuffix(paths[0], "/applications/app/commands") {
		t.Fatalf("expected global path, got: %s", paths[0])
	}
	if !strings.HasSuffix(paths[1], "/applications/app/commands") {
		t.Fatalf("expected global update path, got: %s", paths[1])
	}
}

func TestClearAllAndList(t *testing.T) {
	s, _ := discordgo.New("Bot test")
	paths := []string{}
	s.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.Path)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("[]"))}, nil
	})}
	if err := ClearAll(s, "app", "guild"); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("expected 2 calls, got %d: %v", len(paths), paths)
	}
	paths = nil
	if err := ListCommands(s, "app", "guild"); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("expected 2 get calls, got %d: %v", len(paths), paths)
	}
}
