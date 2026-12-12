package setup

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestNewRegistersAdminSetupCommandAndComponentHandler(t *testing.T) {
	module := New(feature.Dependencies{})
	if module.Name != "setup" || module.ComponentPrefix != componentPrefix || module.ComponentHandler == nil {
		t.Fatalf("unexpected setup module: %#v", module)
	}
	if len(module.Commands) != 1 || module.Commands[0].Definition.Name != "setup" {
		t.Fatalf("expected one /setup command, got %#v", module.Commands)
	}
	if got := *module.Commands[0].Definition.DefaultMemberPermissions; got != int64(discordgo.PermissionAdministrator) {
		t.Fatalf("default permissions = %d, want Administrator", got)
	}
}

func TestSetupPanelShowsGuildSettingsAndSelectionControls(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "setup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	if err := store.SetWelcome(ctx, "guild-a", storage.Welcome{Channel: "welcome-channel", Message: "Hi {user}"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetGeneralLogChannel(ctx, "guild-a", "logs-channel"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetLogChannel(ctx, "guild-a", "ticket", "ticket-channel"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetModuleEnabled(ctx, "guild-a", "roles", false); err != nil {
		t.Fatal(err)
	}

	h := &handler{Dependencies: feature.Dependencies{
		Store:  store,
		Config: config.Config{WelcomeEnabled: true, MessageLogsEnabled: true, RolesEnabled: true},
	}}
	embed, components, err := h.panel(ctx, "guild-a", int64(discordgo.PermissionViewChannel|discordgo.PermissionSendMessages))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<#welcome-channel>", "<#logs-channel>", "<#ticket-channel>", "Message logs", "ปิด", "Embed Links", "Manage Channels", "{user}", "/module", "/roleconfig"} {
		if !strings.Contains(embed.Description+embed.Fields[0].Value, want) {
			t.Errorf("panel is missing %q", want)
		}
	}
	if len(components) != 4 {
		t.Fatalf("got %d component rows, want three selectors and refresh", len(components))
	}
	if got := commonLogChannel(map[string]string{"voice": "a", "message": "b", "member": "a", "mod": "a"}); got != "ตั้งค่าแยกตามประเภทแล้ว" {
		t.Fatalf("commonLogChannel() = %q", got)
	}
	if got, err := store.LogChannel(ctx, "guild-a", "ticket"); err != nil || got != "ticket-channel" {
		t.Fatalf("general log setting changed ticket destination: channel=%q err=%v", got, err)
	}
}

func TestAdministratorAndChannelHelpers(t *testing.T) {
	if isAdministrator(&discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}}}) != true {
		t.Fatal("administrator permission was not recognized")
	}
	if isAdministrator(&discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Member: &discordgo.Member{Permissions: discordgo.PermissionManageGuild}}}) {
		t.Fatal("non-administrator was recognized as an administrator")
	}
	if !isTextChannel(discordgo.ChannelTypeGuildText) || isTextChannel(discordgo.ChannelTypeGuildVoice) {
		t.Fatal("channel type validation is incorrect")
	}
}

func TestHandleComponentRechecksAdministratorForRefreshAndSelection(t *testing.T) {
	for _, id := range []string{"setup_refresh", "setup_welcome_channel"} {
		t.Run(id, func(t *testing.T) {
			var response string
			s := mockSession(func(r *http.Request) (int, string) {
				body, _ := io.ReadAll(r.Body)
				response = string(body)
				return http.StatusNoContent, ""
			})
			h := &handler{}
			i := componentInteraction(id, "guild-a", "user", discordgo.PermissionManageGuild, nil)
			handled, err := h.handleComponent(context.Background(), s, i)
			if err != nil || !handled {
				t.Fatalf("handled=%v err=%v", handled, err)
			}
			if !strings.Contains(response, "Administrator") || !strings.Contains(response, `"flags":64`) {
				t.Fatalf("non-admin interaction was not rejected ephemerally: %s", response)
			}
		})
	}
}

func TestHandleComponentRejectsOtherGuildChannel(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "setup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var response string
	s := mockSession(func(r *http.Request) (int, string) {
		if strings.Contains(r.URL.Path, "/channels/foreign") {
			return http.StatusOK, `{"id":"foreign","guild_id":"guild-b","type":0}`
		}
		body, _ := io.ReadAll(r.Body)
		response = string(body)
		return http.StatusNoContent, ""
	})
	h := &handler{Dependencies: feature.Dependencies{Store: store}}
	i := componentInteraction("setup_welcome_channel", "guild-a", "admin", discordgo.PermissionAdministrator, []string{"foreign"})
	if handled, err := h.handleComponent(context.Background(), s, i); err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if !strings.Contains(response, "เซิร์ฟเวอร์นี้") {
		t.Fatalf("foreign channel was not rejected: %s", response)
	}
	welcome, err := store.Welcome(context.Background(), "guild-a")
	if err != nil || welcome.Channel != "" {
		t.Fatalf("foreign channel changed guild-a welcome config: %#v err=%v", welcome, err)
	}
}

func TestHandleComponentWritesOnlySelectedGuild(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "setup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.SetWelcome(context.Background(), "guild-b", storage.Welcome{Channel: "other-channel", Message: "Welcome {user}"}); err != nil {
		t.Fatal(err)
	}
	s := mockSession(func(r *http.Request) (int, string) {
		if strings.Contains(r.URL.Path, "/channels/selected") {
			return http.StatusOK, `{"id":"selected","guild_id":"guild-a","type":0}`
		}
		return http.StatusNoContent, ""
	})
	h := &handler{Dependencies: feature.Dependencies{Store: store}}
	i := componentInteraction("setup_welcome_channel", "guild-a", "admin", discordgo.PermissionAdministrator, []string{"selected"})
	if handled, err := h.handleComponent(context.Background(), s, i); err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	first, err := store.Welcome(context.Background(), "guild-a")
	if err != nil || first.Channel != "selected" {
		t.Fatalf("guild-a welcome config = %#v err=%v", first, err)
	}
	second, err := store.Welcome(context.Background(), "guild-b")
	if err != nil || second.Channel != "other-channel" || second.Message != "Welcome {user}" {
		t.Fatalf("guild-b welcome config changed: %#v err=%v", second, err)
	}
}

type roundTripFunc func(*http.Request) (int, string)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func mockSession(roundTrip roundTripFunc) *discordgo.Session {
	s, _ := discordgo.New("Bot test-token")
	s.Client = &http.Client{Transport: roundTrip}
	return s
}

func componentInteraction(id, guild, user string, permissions int64, values []string) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID: "interaction-id", AppID: "application-id", Token: "interaction-token", GuildID: guild,
		Type:   discordgo.InteractionMessageComponent,
		Member: &discordgo.Member{User: &discordgo.User{ID: user}, Permissions: permissions},
		Data:   discordgo.MessageComponentInteractionData{CustomID: id, Values: values},
	}}
}

func TestTicketDestinationShowsActualFallback(t *testing.T) {
	for _, tc := range []struct {
		logs     map[string]string
		target   string
		fallback bool
	}{
		{nil, "DM", false},
		{map[string]string{"all": "3"}, "<#3>", true},
		{map[string]string{"mod": "2", "all": "3"}, "<#2>", true},
		{map[string]string{"ticket": "1", "mod": "2", "all": "3"}, "<#1>", false},
	} {
		got := ticketDestination(tc.logs)
		if !strings.Contains(got, tc.target) || strings.Contains(got, "ห้องสำรอง") != tc.fallback {
			t.Fatal(got)
		}
	}
}
