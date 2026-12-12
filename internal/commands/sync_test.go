package commands

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
)

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestSyncUnchangedBothScopes(t *testing.T) {
	r, _ := feature.New(feature.Text("quote", "utility", "Quote", "ok"))
	s, _ := discordgo.New("Bot test")
	var paths []string
	s.Client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" {
			t.Fatal(req.Method)
		}
		paths = append(paths, req.URL.Path)
		return response(200, `[{"id":"12","application_id":"app","guild_id":"g","version":"4","type":1,"name":"quote","description":"Quote","options":[],"dm_permission":true,"default_permission":true,"nsfw":false,"contexts":[2,1,0],"integration_types":[0]}]`), nil
	})}
	for _, global := range []bool{true, false} {
		if err := Sync(s, "app", "g", r, SyncOptions{Global: global}); err != nil {
			t.Fatal(err)
		}
	}
	if len(paths) != 2 || !strings.HasSuffix(paths[0], "/app/commands") || !strings.HasSuffix(paths[1], "/app/guilds/g/commands") {
		t.Fatal(paths)
	}
	empty, _ := feature.New()
	if Sync(s, "app", "g", empty, SyncOptions{Prune: true}) == nil || len(paths) != 2 {
		t.Fatal("empty sync allowed")
	}
}

func TestSyncPreviewAndRetry(t *testing.T) {
	r, _ := feature.New(feature.Text("added", "utility", "New", "ok"), feature.Text("edited", "utility", "New", "ok"))
	s, _ := discordgo.New("Bot test")
	var writes []string
	current := []*discordgo.ApplicationCommand{{Name: "edited", Description: "Old"}, {ID: "9", Name: "obsolete"}, {ID: "10", Type: 2, Name: "user"}}
	fail := true
	s.Client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if !strings.Contains(req.URL.Path, "/app/guilds/one/commands") {
			t.Fatal(req.URL.Path)
		}
		switch req.Method {
		case "GET":
			b, _ := json.Marshal(current)
			return response(200, string(b)), nil
		case "POST":
			var cmd discordgo.ApplicationCommand
			if err := json.NewDecoder(req.Body).Decode(&cmd); err != nil {
				t.Fatal(err)
			}
			writes = append(writes, cmd.Name)
			if cmd.Name == "edited" {
				if fail {
					fail = false
					return response(403, "{}"), nil
				}
				current[0] = &cmd
			} else {
				current = append(current, &cmd)
			}
			return response(200, "{}"), nil
		case "DELETE":
			if !strings.HasSuffix(req.URL.Path, "/9") {
				t.Fatal(req.URL.Path)
			}
			writes = append(writes, "delete")
			return response(204, ""), nil
		default:
			t.Fatal(req.Method)
			return nil, nil
		}
	})}
	if err := Sync(s, "app", "one", r, SyncOptions{Preview: true, Prune: true}); err != nil || len(writes) > 0 {
		t.Fatal(err, writes)
	}
	if err := Sync(s, "app", "one", r, SyncOptions{}); err == nil {
		t.Fatal("expected failed edit")
	}
	if err := Sync(s, "app", "one", r, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(writes, []string{"added", "edited", "edited"}) {
		t.Fatal(writes)
	}
	if err := Sync(s, "app", "one", r, SyncOptions{Prune: true}); err != nil || !slices.Equal(writes, []string{"added", "edited", "edited", "delete"}) {
		t.Fatal(err, writes)
	}
}

func TestMigrationOnlyCleansAfterTarget(t *testing.T) {
	r, _ := feature.New(feature.Text("quote", "utility", "Quote", "ok"))
	s, _ := discordgo.New("Bot test")
	var writes []string
	s.Client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if req.Method == "GET" {
			if strings.Contains(req.URL.Path, "/guilds/g/") {
				return response(200, `[{"id":"3","name":"quote"}]`), nil
			}
			return response(200, "[]"), nil
		}
		writes = append(writes, req.Method)
		if len(writes) == 1 {
			return response(403, "{}"), nil
		}
		if req.Method == "DELETE" {
			return response(204, ""), nil
		}
		return response(200, "[]"), nil
	})}
	opts := SyncOptions{Global: true, ClearGuild: true}
	if Sync(s, "app", "g", r, opts) == nil || len(writes) != 1 {
		t.Fatal(writes)
	}
	if err := Sync(s, "app", "g", r, opts); err != nil || !slices.Equal(writes, []string{"PUT", "PUT", "DELETE"}) {
		t.Fatal(err, writes)
	}
}
