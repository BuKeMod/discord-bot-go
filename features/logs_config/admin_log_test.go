package logs_config

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/storage"
)

type adminLogRoundTrip func(*http.Request) (int, string)

func (f adminLogRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := f(r)
	return &http.Response{StatusCode: code, Status: fmt.Sprintf("%d %s", code, http.StatusText(code)), Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestVerifyAdminLogDestinationRequiresClosedAudienceAndBotPermissions(t *testing.T) {
	s, err := discordgo.New("Bot token")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	s.Client = &http.Client{Transport: adminLogRoundTrip(func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/guilds/guild/roles") {
			seen["roles"]++
		}
		if strings.HasSuffix(r.URL.Path, "/guilds/guild/members/bot") {
			seen["bot"]++
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/channels/channel"):
			return 200, `{"id":"channel","guild_id":"guild","type":0,"permission_overwrites":[{"id":"guild","type":0,"deny":"1024"},{"id":"staff","type":0,"allow":"1024"},{"id":"bot","type":1,"allow":"3072"}]}`
		case strings.HasSuffix(r.URL.Path, "/guilds/guild/roles"):
			return 200, `[{"id":"guild","permissions":"0"},{"id":"staff","permissions":"0"}]`
		case strings.HasSuffix(r.URL.Path, "/guilds/guild/members/bot"):
			return 200, `{"user":{"id":"bot"},"roles":[]}`
		default:
			return 404, r.URL.Path
		}
	})}
	cfg := storage.AdminLogConfig{ChannelID: "channel", StaffRoleID: "staff"}
	if _, err := VerifyAdminLogDestination(context.Background(), s, "guild", "bot", cfg); err != nil {
		t.Fatalf("valid private channel rejected: %v", err)
	}
	if seen["roles"] == 0 || seen["bot"] == 0 {
		t.Fatalf("did not recheck role and bot permissions: %#v", seen)
	}
}

func TestVerifyAdminLogDestinationRejectsUnexpectedAudienceAndAdminEveryone(t *testing.T) {
	for _, tc := range []struct {
		name, everyone, extra string
		roles                 string
		wantError             string
	}{
		{name: "public", everyone: `{"id":"guild","type":0,"allow":"1024"}`, wantError: "private"},
		{name: "other role", everyone: `{"id":"guild","type":0,"deny":"1024"}`, extra: `,{"id":"other","type":0,"allow":"1024"}`, wantError: "audience"},
		{name: "everyone admin", everyone: `{"id":"guild","type":0,"deny":"1024"}`, roles: `[{"id":"guild","permissions":"8"},{"id":"staff","permissions":"0"}]`, wantError: "administrator"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := discordgo.New("Bot token")
			s.Client = &http.Client{Transport: adminLogRoundTrip(func(r *http.Request) (int, string) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/channels/channel"):
					return 200, fmt.Sprintf(`{"id":"channel","guild_id":"guild","type":0,"permission_overwrites":[%s%s,{"id":"staff","type":0,"allow":"1024"},{"id":"bot","type":1,"allow":"3072"}]}`, tc.everyone, tc.extra)
				case strings.HasSuffix(r.URL.Path, "/guilds/guild/roles"):
					roles := tc.roles
					if roles == "" {
						roles = `[{"id":"guild","permissions":"0"},{"id":"staff","permissions":"0"}]`
					}
					return 200, roles
				case strings.HasSuffix(r.URL.Path, "/guilds/guild/members/bot"):
					return 200, `{"user":{"id":"bot"},"roles":[]}`
				default:
					return 404, r.URL.Path
				}
			})}
			_, err := VerifyAdminLogDestination(context.Background(), s, "guild", "bot", storage.AdminLogConfig{ChannelID: "channel", StaffRoleID: "staff"})
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), tc.wantError) {
				t.Fatalf("error = %v, want containing %q", err, tc.wantError)
			}
		})
	}
}
