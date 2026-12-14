package utility_party

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestLegacyPartyButtonsAfterDatabaseReopen(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "legacy-party.db")
	first, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo := &repository{db: first.SQL()}
	if err := repo.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	partyID, err := repo.createParty(ctx, &Party{
		GuildID: "legacy-guild", ChannelID: "legacy-room", HostID: "host", Game: "test",
		MaxPlayers: 3, Status: "open", ExpiresAt: time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	module := New(feature.Dependencies{Store: reopened})
	session, err := discordgo.New("Bot fixture")
	if err != nil {
		t.Fatal(err)
	}
	session.Client = &http.Client{Transport: fixtureHTTP(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}

	button := func(guildID, userID, customID string) *discordgo.InteractionCreate {
		return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID: "interaction", Token: "fixture", GuildID: guildID, Type: discordgo.InteractionMessageComponent,
			Member: &discordgo.Member{User: &discordgo.User{ID: userID}},
			Data:   discordgo.MessageComponentInteractionData{CustomID: customID},
		}}
	}
	click := func(guildID, userID, action string) {
		t.Helper()
		interaction := button(guildID, userID, fmt.Sprintf("party_%s:%d", action, partyID))
		handled, err := module.ComponentHandler(ctx, session, interaction)
		if err != nil || !handled {
			t.Fatalf("legacy %s button handled=%v, err=%v", action, handled, err)
		}
	}
	assertMember := func(userID string, want bool) {
		t.Helper()
		members, err := (&repository{db: reopened.SQL()}).getMembers(ctx, partyID)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, member := range members {
			if member.UserID == userID {
				found = true
				break
			}
		}
		if found != want {
			t.Fatalf("member %q present=%v, want %v (members: %+v)", userID, found, want, members)
		}
	}

	// These custom IDs are the button IDs shipped by v1.0.0.
	legacyJoinID := fmt.Sprintf("party_join:%d", partyID)
	legacyLeaveID := fmt.Sprintf("party_leave:%d", partyID)
	wrongGuildJoin := button("other-guild", "guest", legacyJoinID)
	if handled, err := module.ComponentHandler(ctx, session, wrongGuildJoin); err != nil || !handled {
		t.Fatalf("wrong-guild legacy join handled=%v, err=%v", handled, err)
	}
	assertMember("guest", false)

	click("legacy-guild", "guest", "join")
	assertMember("guest", true)

	wrongGuildLeave := button("other-guild", "guest", legacyLeaveID)
	if handled, err := module.ComponentHandler(ctx, session, wrongGuildLeave); err != nil || !handled {
		t.Fatalf("wrong-guild legacy leave handled=%v, err=%v", handled, err)
	}
	assertMember("guest", true)

	click("legacy-guild", "guest", "leave")
	assertMember("guest", false)
}
