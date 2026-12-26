package mod_actions_test

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/features/mod_actions"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestModerationHierarchy(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "moderation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	registry, err := feature.New(mod_actions.New(feature.Dependencies{Store: store, BotID: "404"}))
	if err != nil {
		t.Fatal(err)
	}

	const (
		guildPath  = "/guilds/100"
		actorPath  = guildPath + "/members/201"
		targetPath = guildPath + "/members/202"
		banPath    = guildPath + "/bans/202"
		modPerms   = discordgo.PermissionBanMembers | discordgo.PermissionKickMembers | discordgo.PermissionModerateMembers
	)
	commands := []struct {
		name, method, path string
		permission         int64
	}{
		{"ban", http.MethodPut, banPath, discordgo.PermissionBanMembers},
		{"kick", http.MethodDelete, targetPath, discordgo.PermissionKickMembers},
		{"timeout", http.MethodPatch, targetPath, discordgo.PermissionModerateMembers},
		{"untimeout", http.MethodPatch, targetPath, discordgo.PermissionModerateMembers},
	}
	allCommands := []string{"ban", "kick", "timeout", "untimeout"}
	tests := []struct {
		name, ownerID, actorRoles, targetRoles string
		targetStatus                           int
		targetBody                             string
		allowed                                []string
		lookupError, noCommandPermission       bool
	}{
		{name: "lower role", targetRoles: `["301"]`, allowed: allCommands},
		{name: "everyone is lowest", targetRoles: `[]`, allowed: allCommands},
		{name: "same highest role with bot above both", targetRoles: `["305"]`},
		{name: "higher role with bot above both", targetRoles: `["307","301"]`},
		{name: "equal position smaller target snowflake ranks higher", targetRoles: `["304"]`},
		{name: "equal position larger target snowflake ranks lower", targetRoles: `["1006"]`, allowed: allCommands},
		{name: "guild owner target", ownerID: "202", targetRoles: `[]`},
		{name: "guild owner actor", ownerID: "201", actorRoles: `[]`, targetRoles: `["307"]`, allowed: allCommands},
		{name: "administrator actor cannot bypass hierarchy", actorRoles: `["303"]`, targetRoles: `["307"]`},
		{name: "target administrator through secondary role", targetRoles: `["301","303"]`, allowed: []string{"ban", "kick"}},
		{name: "permission revoked since interaction", actorRoles: `["307"]`, targetRoles: `["301"]`},
		{name: "command permission still required", targetRoles: `["301"]`, noCommandPermission: true},
		{name: "unresolved target role", targetRoles: `["999"]`, lookupError: true},
		{name: "unresolved actor role", actorRoles: `["305","999"]`, targetRoles: `[]`, lookupError: true},
		{name: "confirmed non-member", targetStatus: http.StatusNotFound, targetBody: `{"code":10007}`, allowed: []string{"ban"}},
		{name: "generic 404 does not establish absence", targetStatus: http.StatusNotFound, targetBody: `{"code":0}`, lookupError: true},
		{name: "lookup forbidden", targetStatus: http.StatusForbidden, targetBody: `{"code":50013}`, lookupError: true},
		{name: "malformed member response", targetStatus: http.StatusOK, targetBody: `null`, lookupError: true},
	}
	for _, command := range commands {
		t.Run(command.name, func(t *testing.T) {
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					s, err := discordgo.New("Bot test-token")
					if err != nil {
						t.Fatal(err)
					}
					ownerID, actorRoles := tt.ownerID, tt.actorRoles
					if ownerID == "" {
						ownerID = "200"
					}
					if actorRoles == "" {
						actorRoles = `["305"]`
					}
					guild := fmt.Sprintf(`{"id":"100","owner_id":%q,"roles":[
						{"id":"100","position":0}, {"id":"301","position":3},
						{"id":"303","position":2,"permissions":"8"}, {"id":"304","position":5},
						{"id":"305","position":5,"permissions":"%d"}, {"id":"1006","position":5},
						{"id":"307","position":7}, {"id":"309","position":9}
					]}`, ownerID, modPerms)
					mutations := 0
					s.Client = &http.Client{Transport: moderationTransport(func(req *http.Request) (*http.Response, error) {
						path := strings.TrimPrefix(req.URL.Path, "/api/v"+discordgo.APIVersion)
						if req.Method == command.method && path == command.path {
							mutations++
							return discordResponse(http.StatusNoContent, ""), nil
						}
						if req.Method != http.MethodGet {
							t.Errorf("unexpected Discord request: %s %s", req.Method, path)
							return nil, fmt.Errorf("unexpected Discord request: %s %s", req.Method, path)
						}
						switch path {
						case guildPath:
							return discordResponse(http.StatusOK, guild), nil
						case actorPath:
							return discordResponse(http.StatusOK, `{"user":{"id":"201"},"roles":`+actorRoles+`}`), nil
						case targetPath:
							if tt.targetStatus != 0 {
								return discordResponse(tt.targetStatus, tt.targetBody), nil
							}
							return discordResponse(http.StatusOK, `{"user":{"id":"202"},"roles":`+tt.targetRoles+`}`), nil
						case guildPath + "/members/404":
							return discordResponse(http.StatusOK, `{"user":{"id":"404","bot":true},"roles":["309"]}`), nil
						default:
							t.Errorf("unexpected Discord request: GET %s", path)
							return nil, fmt.Errorf("unexpected Discord request: GET %s", path)
						}
					})}

					permissions := command.permission
					if tt.noCommandPermission {
						permissions = 0
					}
					i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
						Type: discordgo.InteractionApplicationCommand, GuildID: "100",
						Member: &discordgo.Member{User: &discordgo.User{ID: "201", Username: "moderator"}, Permissions: permissions},
						Data: discordgo.ApplicationCommandInteractionData{Name: command.name, Options: []*discordgo.ApplicationCommandInteractionDataOption{
							{Name: "user", Type: discordgo.ApplicationCommandOptionUser, Value: "202"},
						}},
					}}
					message, err := registry.Execute(t.Context(), s, i)
					if slices.Contains(tt.allowed, command.name) {
						if err != nil || mutations != 1 || !strings.Contains(message, "สำเร็จ") {
							t.Fatalf("allowed command: mutations = %d, message = %q, error = %v", mutations, message, err)
						}
					} else if mutations != 0 || (err != nil) != tt.lookupError || (err == nil && (message == "" || strings.Contains(message, "สำเร็จ"))) {
						t.Fatalf("denied command: mutations = %d, message = %q, error = %v", mutations, message, err)
					}
				})
			}
		})
	}
}

type moderationTransport func(*http.Request) (*http.Response, error)

func (f moderationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func discordResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
