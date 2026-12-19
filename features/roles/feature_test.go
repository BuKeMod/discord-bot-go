package roles

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestSafeRole(t *testing.T) {
	cases := []struct {
		name string
		role *discordgo.Role
		want bool
	}{
		{"cosmetic", &discordgo.Role{ID: "role", Position: 1}, true},
		{"everyone", &discordgo.Role{ID: "guild"}, false},
		{"managed", &discordgo.Role{ID: "role", Managed: true}, false},
		{"administrator", &discordgo.Role{ID: "role", Permissions: discordgo.PermissionAdministrator}, false},
		{"unknown permission", &discordgo.Role{ID: "role", Permissions: 1 << 60}, false},
		{"equal", &discordgo.Role{ID: "role", Position: 5}, false},
		{"higher", &discordgo.Role{ID: "role", Position: 6}, false},
		{"missing", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := SafeRole(c.role, "guild", 5); got != c.want {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}

func TestRoleDenyWhileReadingDiscordPreventsGrant(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		t.Run(map[bool]string{false: "allowed", true: "revoked"}[revoke], func(t *testing.T) {
			store, err := storage.Open(filepath.Join(t.TempDir(), "roles.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			if err := store.Allow(t.Context(), "guild", "role", true); err != nil {
				t.Fatal(err)
			}
			registry, err := feature.New(New(feature.Dependencies{Store: store, BotID: "bot"}))
			if err != nil {
				t.Fatal(err)
			}
			s, _ := discordgo.New("Bot fixture")
			grants := 0
			s.Client = &http.Client{Transport: roleTransport(func(r *http.Request) (*http.Response, error) {
				body, status := "{}", http.StatusOK
				switch {
				case strings.HasSuffix(r.URL.Path, "/members/bot"):
					body = `{"roles":["bot-role"]}`
				case strings.HasSuffix(r.URL.Path, "/guilds/guild/roles"):
					if revoke {
						if _, err := registry.Execute(t.Context(), s, roleInteraction("roleconfig", "deny", discordgo.PermissionAdministrator)); err != nil {
							t.Fatal(err)
						}
					}
					body = `[{"id":"guild","permissions":"0","position":0},{"id":"bot-role","permissions":"268435456","position":10},{"id":"role","permissions":"0","position":1}]`
				case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/members/actor/roles/role"):
					grants++
					status = http.StatusNoContent
				default:
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			if _, err := registry.Execute(t.Context(), s, roleInteraction("role", "add", 0)); err != nil {
				t.Fatal(err)
			}
			if (grants == 1) == revoke {
				t.Fatalf("grant count = %d, revoked = %t", grants, revoke)
			}
		})
	}
}

func roleInteraction(command, action string, permissions int64) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionApplicationCommand, GuildID: "guild",
		Member: &discordgo.Member{User: &discordgo.User{ID: "actor"}, Permissions: permissions},
		Data: discordgo.ApplicationCommandInteractionData{Name: command, Options: []*discordgo.ApplicationCommandInteractionDataOption{
			{Name: "action", Value: action}, {Name: "role", Value: "role"},
		}},
	}}
}

type roleTransport func(*http.Request) (*http.Response, error)

func (f roleTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
