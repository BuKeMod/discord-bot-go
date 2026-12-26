package storage_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"

	party "personal-discord-bot/features/utility_party"
	voice "personal-discord-bot/features/voice_activity"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestBaselinePartyVoiceToggles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	// Between the two owners in ID order, check Party is installed and Voice is still pending.
	probe := storage.Migrations{Module: "V", Steps: []string{
		`CREATE TEMP TABLE ordering (ready INTEGER CHECK(ready = 1));`,
		`INSERT INTO ordering SELECT count(*) FROM schema_migrations
		 WHERE (module='Utility_party' AND version=1)
		 AND NOT EXISTS (SELECT 1 FROM schema_migrations WHERE module='Voice_activity');`,
	}}
	store := openFeatureBaseline(t, path, voice.Migrations(), probe, party.Migrations())
	status, err := storage.DatabaseStatus(path, map[string]int64{"core": 4, "Utility_party": 1, "V": 2, "Voice_activity": 1})
	if err != nil || !strings.Contains(status, `"Utility_party" recorded=1 supported=1`) || !strings.Contains(status, `"Voice_activity" recorded=1 supported=1`) {
		t.Fatalf("installed: %s, %v", status, err)
	}
	schemaVersion := func() int {
		t.Helper()
		var version int
		if err := store.SQL().QueryRow("PRAGMA schema_version").Scan(&version); err != nil {
			t.Fatal(err)
		}
		return version
	}
	initial := schemaVersion()
	for _, group := range []string{"party", "voice"} {
		for _, enabled := range []bool{false, true, false} {
			if err := store.SetModuleEnabled(t.Context(), "guild", group, enabled); err != nil {
				t.Fatal(err)
			}
			if schemaVersion() != initial {
				t.Fatalf("toggling %s changed the schema", group)
			}
		}
	}
}

func TestBaselinePartyVoiceRemovalWarnings(t *testing.T) {
	var warnings bytes.Buffer
	previous := slog.Default()
	defer slog.SetDefault(previous)
	slog.SetDefault(slog.New(slog.NewTextHandler(&warnings, &slog.HandlerOptions{Level: slog.LevelWarn})))

	path := filepath.Join(t.TempDir(), "bot.db")
	installed := []storage.Migrations{party.Migrations(), voice.Migrations()}
	store := openFeatureBaseline(t, path, installed...)
	for _, group := range []string{"party", "voice"} {
		if err := store.SetModuleEnabled(t.Context(), "guild", group, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := openFeatureBaseline(t, path, installed...)
	if err := restarted.Close(); err != nil {
		t.Fatal(err)
	}
	if warnings.Len() != 0 {
		t.Fatalf("disabled features reported as removed: %s", warnings.String())
	}

	openFeatureBaseline(t, path)
	for _, id := range []string{"Utility_party", "Voice_activity"} {
		if !strings.Contains(warnings.String(), id) {
			t.Errorf("missing removal warning for %s: %s", id, warnings.String())
		}
	}
}

func openFeatureBaseline(t *testing.T, path string, installed ...storage.Migrations) *storage.Store {
	t.Helper()
	store, err := storage.OpenBaseline(path, installed...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestBaselinePartyVoiceReinstall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	// Simulate newer releases carrying existing rosters and accumulated time.
	p, v := party.Migrations(), voice.Migrations()
	p.Steps = append(p.Steps, `INSERT INTO utility_parties(id,guild_id,channel_id,host_id,game,created_at,expires_at)
		VALUES(1,'guild','room','host','game',1,0);
		INSERT INTO utility_party_members VALUES(1,'host','main',1),(1,'player','main',2);`)
	v.Steps = append(v.Steps, `INSERT INTO voice_activity VALUES('guild','player',125,1000);`)
	if err := openFeatureBaseline(t, path, p, v).Close(); err != nil {
		t.Fatal(err)
	}
	if err := openFeatureBaseline(t, path).Close(); err != nil {
		t.Fatal(err)
	}
	for _, old := range []storage.Migrations{party.Migrations(), voice.Migrations()} {
		store, err := storage.OpenBaseline(path, old)
		if store != nil {
			store.Close()
			t.Fatalf("accepted stale %s", old.Module)
		}
		if err == nil || !strings.Contains(err.Error(), `"`+old.Module+`" recorded=2 supported=1`) {
			t.Fatalf("reinstall %s: %v", old.Module, err)
		}
	}

	// Replaying either seed migration would violate its primary key.
	deps := feature.Dependencies{Store: openFeatureBaseline(t, path, p, v)}
	session, err := discordgo.New("Bot fixture")
	if err != nil {
		t.Fatal(err)
	}
	var response partyReply
	session.Client = &http.Client{Transport: &response}
	click := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID: "1", Token: "fixture", GuildID: "guild", Type: discordgo.InteractionMessageComponent,
		Member: &discordgo.Member{User: &discordgo.User{ID: "player"}},
		Data:   discordgo.MessageComponentInteractionData{CustomID: "party_join:1"},
	}}
	handled, err := party.New(deps).ComponentHandler(t.Context(), session, click)
	if err != nil || !handled || response.Data == nil || !strings.Contains(response.Data.Content, "อยู่ในรายชื่อผู้เล่นตัวจริงอยู่แล้ว") {
		t.Fatalf("existing party member: %+v, %v", response.Data, err)
	}
	ctx, reply := feature.ContextWithResponse(t.Context())
	for _, cmd := range voice.New(deps).Commands {
		if cmd.Definition.Name == "voicetop" {
			_, err := cmd.Execute(ctx, session, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "guild"}})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if reply.Embed == nil || !strings.Contains(reply.Embed.Description, "<@player> — **2 นาที 5 วินาที**") {
		t.Fatalf("voice leaderboard: %+v", reply.Embed)
	}
}

type partyReply discordgo.InteractionResponse

func (reply *partyReply) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	if err := json.NewDecoder(req.Body).Decode(reply); err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header), Body: http.NoBody}, nil
}
