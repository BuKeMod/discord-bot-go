package setup

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
)

func TestNewRegistersAdminSetupCommandAndComponentHandler(t *testing.T) {
	module := New(feature.Dependencies{})
	if module.Name != "setup" || module.ComponentPrefix != componentPrefix || module.ComponentHandler == nil {
		t.Fatalf("unexpected setup module: %#v", module)
	}
	if len(module.Commands) != 2 || module.Commands[0].Definition.Name != "setup" || module.Commands[1].Definition.Name != "repair" {
		t.Fatalf("expected /setup and /repair commands, got %#v", module.Commands)
	}
	if got := module.Commands[1].Definition.DefaultMemberPermissions; got == nil || *got != discordgo.PermissionAdministrator {
		t.Fatal("/repair must require administrator")
	}
	if got := *module.Commands[0].Definition.DefaultMemberPermissions; got != int64(discordgo.PermissionAdministrator) {
		t.Fatalf("default permissions = %d, want Administrator", got)
	}
}

func TestSetupOffersDirectAdminActions(t *testing.T) {
	h := &handler{}
	ctx, response := feature.ContextWithResponse(context.Background())
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "guild-a", Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}}}
	got, err := h.execute(ctx, nil, i)
	if err != nil {
		t.Fatal(err)
	}
	if response.Embed == nil || len(response.Components) == 0 {
		t.Fatalf("expected guided setup, got %q", got)
	}
	buttons := map[string]bool{}
	for _, row := range response.Components {
		for _, b := range row.(discordgo.ActionsRow).Components {
			buttons[b.(discordgo.Button).CustomID] = true
		}
	}
	for _, id := range []string{"settings:ticket:start", "settings:welcome:home", "settings:logs:home", "setup_doctor", "setup_module", "setup_repair"} {
		if !buttons[id] {
			t.Errorf("missing %s", id)
		}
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
