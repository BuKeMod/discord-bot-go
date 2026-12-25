package utility_party

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/bwmarrin/discordgo"
	_ "modernc.org/sqlite"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

type fixtureHTTP func(*http.Request) (*http.Response, error)

func (f fixtureHTTP) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestExistingPartyButtonAfterRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "legacy.db")
	first, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	r := &repository{db: first.SQL()}
	if err := r.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	id, err := r.createParty(ctx, &Party{GuildID: "old-guild", HostID: "host", ChannelID: "room", Game: "test",
		MaxPlayers: 3, Status: "open", ExpiresAt: time.Now().Add(time.Hour).Unix()})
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
	session, _ := discordgo.New("Bot fixture")
	session.Client = &http.Client{Transport: fixtureHTTP(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	for _, guild := range []string{"wrong-guild", "old-guild"} {
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID: "interaction", Token: "fixture", GuildID: guild, Type: discordgo.InteractionMessageComponent,
			Member: &discordgo.Member{User: &discordgo.User{ID: "guest"}},
			Data:   discordgo.MessageComponentInteractionData{CustomID: fmt.Sprintf("party_join:%d", id)},
		}}
		if handled, err := module.ComponentHandler(ctx, session, i); err != nil || !handled {
			t.Fatal(handled, err)
		}
		members, err := (&repository{db: reopened.SQL()}).getMembers(ctx, id)
		want := 1
		if guild == "old-guild" {
			want = 2
		}
		if err != nil || len(members) != want {
			t.Fatalf("members = %+v, err = %v, want count %d", members, err, want)
		}
	}
}

func TestPartyWorkerHonorsScopeAndRetriesCardEdit(t *testing.T) {
	s, err := storage.Open(filepath.Join(t.TempDir(), "parties.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.ConfigureGuilds([]string{"allowed", "paused"}, nil, nil)
	ctx := t.Context()
	if err := s.SetModuleEnabled(ctx, "paused", "party", false); err != nil {
		t.Fatal(err)
	}
	r := &repository{db: s.SQL()}
	if err := r.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, guild := range []string{"allowed", "paused", "denied"} {
		id, err := r.createParty(ctx, &Party{GuildID: guild, ChannelID: guild, MessageID: "card", HostID: "host", Status: "open", Game: "@everyone <@intruder>", MaxPlayers: 1, TargetTime: "soon", ExpiresAt: time.Now().Unix() - 1})
		if err != nil {
			t.Fatal(err)
		}
		ids[guild] = id
	}
	session, _ := discordgo.New("Bot test")
	posts, edits := 0, 0
	session.Client = &http.Client{Transport: fixtureHTTP(func(req *http.Request) (*http.Response, error) {
		if !strings.Contains(req.URL.Path, "/channels/allowed/") {
			t.Fatalf("crossed policy: %s", req.URL.Path)
		}
		status := http.StatusOK
		if req.Method == http.MethodPost {
			posts++
			var body struct {
				AllowedMentions struct {
					Users, Parse []string `json:",omitempty"`
				} `json:"allowed_mentions"`
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.AllowedMentions.Parse == nil || len(body.AllowedMentions.Parse) != 0 || len(body.AllowedMentions.Users) != 1 || body.AllowedMentions.Users[0] != "host" {
				t.Fatalf("unexpected mention permissions: %+v %v", body, err)
			}
		} else if req.Method == http.MethodPatch {
			edits++
			if edits == 1 {
				status = http.StatusForbidden
			}
			if edits > 1 {
				b, _ := io.ReadAll(req.Body)
				if !strings.Contains(string(b), "สมาชิกตัวจริงครบ") {
					t.Fatalf("wrong expiry status: %s", b)
				}
			}
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"id":"card"}`))}, nil
	})}
	w := &worker{repo: r, store: s, botID: "bot"}
	w.checkExpired(ctx, session)
	w.refreshPendingCards(ctx, session)
	w.refreshPendingCards(ctx, session)
	w.checkExpired(ctx, session)
	if posts != 1 || edits != 2 {
		t.Fatalf("posts=%d edits=%d", posts, edits)
	}
	for g, id := range ids {
		p, err := r.getParty(ctx, id)
		if err != nil || (p.Status == "expired") != (g == "allowed") {
			t.Fatalf("unexpected %s state: %+v %v", g, p, err)
		}
	}
}

func TestOnlyReservesRemainAfterHostLeaves(t *testing.T) {
	s, err := storage.Open(filepath.Join(t.TempDir(), "parties.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r := &repository{db: s.SQL()}
	ctx := t.Context()
	if err := r.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	id, err := r.createParty(ctx, &Party{GuildID: "g", HostID: "host", Status: "open", MaxPlayers: 5})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"host", "reserve-1", "reserve-2"} {
		if _, err := r.join(ctx, id, name, "sub"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.db.Exec(`UPDATE utility_party_members SET joined_at=CASE user_id WHEN 'reserve-1' THEN 1 ELSE 2 END`); err != nil {
		t.Fatal(err)
	}
	if result, err := r.leave(ctx, id, "host"); err != nil || !result.WasMember || result.PromotedUserID != "" {
		t.Fatal(result, err)
	}
	p, err := r.getParty(ctx, id)
	if err != nil || p.HostID != "reserve-1" {
		t.Fatal(p, err)
	}
	if ok, err := r.cancel(ctx, id, "host", false); err != nil || ok {
		t.Fatal("former host retained control", ok, err)
	}
	if ok, err := r.cancel(ctx, id, "reserve-1", false); err != nil || !ok {
		t.Fatal("new reserve host cannot cancel", ok, err)
	}
}

func TestPublishingPartyRecoversCardFromDiscord(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "party.db")
	s, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	r := &repository{db: s.SQL()}
	if err := r.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	id, err := r.createParty(ctx, &Party{GuildID: "g", ChannelID: "room", HostID: "host", Status: "publishing", MaxPlayers: 5})
	if err != nil {
		t.Fatal(err)
	}
	if result, err := r.join(ctx, id, "guest", "main"); err != nil || result.ActionTaken != "party_closed" {
		t.Fatalf("unpublished party accepted player: %+v %v", result, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r = &repository{db: s.SQL()}
	session, _ := discordgo.New("Bot test")
	session.Client = &http.Client{Transport: fixtureHTTP(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Fatalf("publication should not create another card: %s", req.Method)
		}
		body := fmt.Sprintf(`[{"id":"fake","channel_id":"room","author":{"id":"other"},"embeds":[{"footer":{"text":"Party ID: #%d • card"}}]}, {"id":"card","channel_id":"room","author":{"id":"bot"},"embeds":[{"footer":{"text":"Party ID: #%d • card"}}]}]`, id, id)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	(&worker{repo: r, store: s, botID: "bot"}).recoverPublishing(ctx, session)
	p, err := r.getParty(ctx, id)
	if err != nil || p.Status != "open" || p.MessageID != "card" {
		t.Fatalf("did not adopt published card: %+v %v", p, err)
	}
}

func TestPartyRosterFitsEmbedAndShowsFinalCount(t *testing.T) {
	p := &Party{Game: "test", HostID: "host", MaxPlayers: 50, Status: "expired"}
	members := make([]PartyMember, 0, 150)
	for n := range 150 {
		role := "sub"
		if n < p.MaxPlayers {
			role = "main"
		}
		members = append(members, PartyMember{Role: role, UserID: fmt.Sprintf("%018d", n+1)})
	}
	for _, field := range buildPartyEmbed(p, members).Fields {
		if len(utf16.Encode([]rune(field.Value))) > 1024 || strings.Contains(field.Value, "คนยังไม่ครบ") {
			t.Fatalf("invalid full roster field %s (length %d)", field.Name, len(field.Value))
		}
	}
}

func TestTerminalPartyCannotReopenAndHostInsertIsAtomic(t *testing.T) {
	s, err := storage.Open(filepath.Join(t.TempDir(), "party.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r := &repository{db: s.SQL()}
	ctx := t.Context()
	if err := r.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	p := &Party{GuildID: "g", ChannelID: "c", HostID: "host", MaxPlayers: 3, Status: "open", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	id, err := r.createParty(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.join(ctx, id, "guest", "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.cancel(ctx, id, p.HostID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.leave(ctx, id, "guest"); err != nil {
		t.Fatal(err)
	}
	got, err := r.getParty(ctx, id)
	if err != nil || got.Status != "cancelled" {
		t.Fatalf("terminal state overwritten: %+v %v", got, err)
	}
	if _, err := r.db.Exec(`CREATE TRIGGER decline_host BEFORE INSERT ON utility_party_members BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.createParty(ctx, p); err == nil {
		t.Fatal("host failure ignored")
	}
	var count int
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM utility_parties`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("stranded party: %d %v", count, err)
	}
}

func TestParseGameTime(t *testing.T) {
	cases := []struct {
		input       string
		expectEmpty bool
	}{
		{"now", false},
		{"ตอนนี้", false},
		{"30m", false},
		{"21:00", false},
		{"", false},
	}

	for _, c := range cases {
		display, _ := ParseGameTime(c.input)
		if display == "" {
			t.Errorf("ParseGameTime(%q) returned empty display", c.input)
		}
	}
}

func TestPartyStorage(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	defer db.Close()

	repo := &repository{db: db}
	ctx := context.Background()

	if err := repo.migrate(ctx); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}

	now := time.Now().Unix()
	p := &Party{
		GuildID:    "guild_1",
		ChannelID:  "chan_1",
		HostID:     "user_host",
		Game:       "Valorant",
		MaxPlayers: 2,
		TargetTime: "21:00 น.",
		Note:       "Test note",
		CreatedAt:  now,
		ExpiresAt:  now + 3600,
		Status:     "open",
	}

	partyID, err := repo.createParty(ctx, p)
	if err != nil {
		t.Fatalf("createParty failed: %v", err)
	}
	if partyID <= 0 {
		t.Fatalf("expected positive partyID, got %d", partyID)
	}

	// Host should be automatically in main
	members, err := repo.getMembers(ctx, partyID)
	if err != nil {
		t.Fatalf("getMembers failed: %v", err)
	}
	if len(members) != 1 || members[0].UserID != "user_host" || members[0].Role != "main" {
		t.Fatalf("unexpected members: %+v", members)
	}

	// Join user 2 into main -> should become full (MaxPlayers = 2)
	res, err := repo.join(ctx, partyID, "user_2", "main")
	if err != nil {
		t.Fatalf("join user_2 failed: %v", err)
	}
	if !res.IsNowFull || res.ActionTaken != "joined_main" {
		t.Fatalf("expected party to be full, got %+v", res)
	}

	// Join user 3 into main -> should be rejected because main is full
	res3, err := repo.join(ctx, partyID, "user_3", "main")
	if err != nil {
		t.Fatalf("join user_3 failed: %v", err)
	}
	if res3.ActionTaken != "main_full" {
		t.Fatalf("expected main_full, got %s", res3.ActionTaken)
	}

	// Join user 3 into sub -> should succeed
	res3Sub, err := repo.join(ctx, partyID, "user_3", "sub")
	if err != nil {
		t.Fatalf("join sub failed: %v", err)
	}
	if res3Sub.ActionTaken != "joined_sub" {
		t.Fatalf("expected joined_sub, got %s", res3Sub.ActionTaken)
	}

	// User 2 leaves -> User 3 (sub) should be automatically promoted to main!
	leaveRes, err := repo.leave(ctx, partyID, "user_2")
	if err != nil {
		t.Fatalf("leave failed: %v", err)
	}
	if !leaveRes.WasMember {
		t.Fatal("expected WasMember true")
	}
	if leaveRes.PromotedUserID != "user_3" {
		t.Fatalf("expected user_3 promoted, got %s", leaveRes.PromotedUserID)
	}

	// Cancel party
	if _, err := repo.cancel(ctx, partyID, p.HostID, false); err != nil {
		t.Fatalf("cancel failed: %v", err)
	}
	cancelledParty, _ := repo.getParty(ctx, partyID)
	if cancelledParty.Status != "cancelled" {
		t.Fatalf("expected cancelled status, got %s", cancelledParty.Status)
	}
}
