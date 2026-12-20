package welcome

import (
	"context"
	"github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"path/filepath"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
	"strings"
	"testing"
)

type settingsRT func(*http.Request) (int, string)

func (f settingsRT) RoundTrip(r *http.Request) (*http.Response, error) {
	code, b := f(r)
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(b)), Request: r}, nil
}
func TestWelcomeProviderRejectsForgedCrossGuildAndNonAdmin(t *testing.T) {
	st, e := storage.Open(filepath.Join(t.TempDir(), "w.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	h := &handler{Dependencies: feature.Dependencies{Store: st}}
	reply := ""
	s, _ := discordgo.New("Bot token")
	s.Client = &http.Client{Transport: settingsRT(func(r *http.Request) (int, string) {
		if strings.Contains(r.URL.Path, "/channels/foreign") {
			return 200, `{"id":"foreign","guild_id":"other","type":0}`
		}
		b, _ := io.ReadAll(r.Body)
		reply = string(b)
		return 204, ""
	})}
	call := func(perms int64) {
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", AppID: "a", Token: "t", Type: discordgo.InteractionMessageComponent, GuildID: "guild", Member: &discordgo.Member{Permissions: perms}, Data: discordgo.MessageComponentInteractionData{CustomID: "settings:welcome:channel", Values: []string{"foreign"}}}}
		_ = h.Handle(context.Background(), s, i)
	}
	call(discordgo.PermissionAdministrator)
	w, _ := st.Welcome(context.Background(), "guild")
	if w.Channel != "" {
		t.Fatal("cross-guild channel persisted")
	}
	call(0)
	if !strings.Contains(reply, "Administrator") {
		t.Fatalf("missing auth denial: %s", reply)
	}
}
func TestWelcomeProviderSavesChannelAndSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "persist.db")
	st, e := storage.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	h := &handler{Dependencies: feature.Dependencies{Store: st, BotID: "bot"}}
	s, _ := discordgo.New("Bot token")
	s.Client = &http.Client{Transport: settingsRT(func(r *http.Request) (int, string) {
		switch {
		case strings.Contains(r.URL.Path, "/channels/c"):
			return 200, `{"id":"c","guild_id":"g","type":0}`
		case strings.Contains(r.URL.Path, "/guilds/g/members/bot"):
			return 200, `{"roles":["r"]}`
		case strings.Contains(r.URL.Path, "/guilds/g/roles"):
			return 200, `[{"id":"g","permissions":"8"},{"id":"r","permissions":"8"}]`
		default:
			return 204, ""
		}
	})}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", AppID: "a", Token: "t", Type: discordgo.InteractionMessageComponent, GuildID: "g", Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Data: discordgo.MessageComponentInteractionData{CustomID: "settings:welcome:channel", Values: []string{"c"}}}}
	if e = h.Handle(context.Background(), s, i); e != nil {
		t.Fatal(e)
	}
	st.Close()
	st, e = storage.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	w, e := st.Welcome(context.Background(), "g")
	if e != nil || w.Channel != "c" || w.Message == "" {
		t.Fatalf("welcome=%#v err=%v", w, e)
	}
}
