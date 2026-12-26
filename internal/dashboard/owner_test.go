package dashboard

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/features/admin_module"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestOwnerDashboard(t *testing.T) {
	s, admin := testServer(t)
	*admin = false
	path := filepath.Join(t.TempDir(), ".env")
	configure := func(owner string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("DISCORD_TOKEN=test\nBOT_OWNER_ID="+owner+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.LoadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		s.cfg.BotConfig = cfg
	}
	configure(userID)
	if w := request(s, "GET", "/owner", nil, true); w.Code != 200 || !strings.Contains(w.Body.String(), "Owner Dashboard") {
		t.Fatalf("bot owner without admin: %d %s", w.Code, w.Body)
	}
	if w := request(s, "GET", "/", nil, true); !strings.Contains(w.Body.String(), `href="/owner"`) {
		t.Fatal("owner link missing")
	}
	if w := request(s, "GET", "/owner", nil, false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := request(s, "POST", "/owner", url.Values{"csrf": {"fake"}}, true); w.Code != 403 {
		t.Fatal(w.Code)
	}
	*admin = true
	for _, id := range []string{"", "invalid", guildB, userID + "," + guildA} {
		configure(id)
		if w := request(s, "GET", "/owner?user="+id, nil, true); w.Code != 403 {
			t.Fatalf("owner %q: %d", id, w.Code)
		}
		if w := request(s, "GET", "/", nil, true); strings.Contains(w.Body.String(), `href="/owner"`) {
			t.Fatal("owner link visible to admin")
		}
	}
	s.discord.Client.Transport = roundTrip(func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/members/"+userID) {
			return 200, `{"roles":[]}`
		}
		return 200, `{"id":"` + guildA + `","owner_id":"` + userID + `"}`
	})
	configure(guildB)
	if w := request(s, "GET", "/guild/"+guildA+"/modules", nil, true); w.Code != 200 {
		t.Fatalf("guild owner denied guild access: %d", w.Code)
	}
	if w := request(s, "GET", "/owner?user="+guildB, nil, true); w.Code != 403 {
		t.Fatalf("guild owner accessing bot controls: %d", w.Code)
	}
	configure(userID)
	sess := s.sessions["session"]
	sess.expires = time.Now().Add(-time.Minute)
	s.sessions["session"] = sess
	if w := request(s, "GET", "/owner", nil, true); w.Code != 401 {
		t.Fatal(w.Code)
	}
}

func TestOwnerRestrictionRequiresOwnerAndCSRFAndAppliesToGuildSettings(t *testing.T) {
	s, _ := testServer(t)
	s.cfg.BotConfig.BotOwnerID = userID
	store, err := storage.Open(filepath.Join(t.TempDir(), "owner.db"))
	if err != nil {
		t.Fatal(err)
	}
	store.ConfigureGuilds([]string{guildA, guildB}, nil, nil)
	t.Cleanup(func() { _ = store.Close() })
	s.store = store
	if err := store.SetModuleEnabled(context.Background(), guildA, "moderation", true); err != nil {
		t.Fatal(err)
	}
	registry, err := feature.New(admin_module.New(feature.Dependencies{Store: s.store}), feature.Module{Name: "moderation_fixture", Group: "moderation"}, feature.Module{Name: "party", Group: "party"})
	if err != nil {
		t.Fatal(err)
	}
	s.registry = registry
	if w := request(s, "GET", "/owner?guild="+guildA, nil, true); w.Code != 200 || !strings.Contains(w.Body.String(), "ข้อจำกัดของเซิร์ฟเวอร์") {
		t.Fatalf("owner guild controls: %d %s", w.Code, w.Body)
	}
	post := url.Values{"guild": {guildA}, "group": {"moderation"}, "restricted": {"true"}, "csrf": {"wrong"}}
	if w := request(s, "POST", "/owner", post, true); w.Code != http.StatusForbidden {
		t.Fatalf("bad csrf: %d", w.Code)
	}
	post.Set("csrf", "csrf")
	if w := request(s, "POST", "/owner", post, true); w.Code != http.StatusSeeOther {
		t.Fatalf("restriction save: %d %s", w.Code, w.Body)
	}
	if s.store.GroupAllowed(guildA, "moderation") || !s.store.GroupAllowed(guildB, "moderation") {
		t.Fatal("restriction did not apply to Guild A only")
	}
	values := url.Values{"csrf": {"csrf"}, "module": {"moderation"}, "enabled": {"false"}, "confirm": {"yes"}, "version": {"0"}}
	if w := request(s, "POST", "/guild/"+guildA+"/modules", values, true); w.Code != http.StatusBadRequest {
		t.Fatalf("conflicting dashboard setting: %d %s", w.Code, w.Body)
	}
	discord, err := discordgo.New("Bot fixture")
	if err != nil {
		t.Fatal(err)
	}
	discord.Client.Transport = roundTrip(func(*http.Request) (int, string) { return http.StatusNoContent, "" })
	interaction := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID: "1", Token: "fixture", Type: discordgo.InteractionMessageComponent, GuildID: guildA,
		Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator},
		Data:   discordgo.MessageComponentInteractionData{CustomID: "module_set:off:moderation"},
	}}
	if err := registry.ExecuteComponent(context.Background(), discord, interaction); err != nil {
		t.Fatalf("Discord module control: %v", err)
	}
	var configured int
	if err := s.store.SQL().QueryRow("SELECT enabled FROM guild_modules WHERE guild=? AND module=?", guildA, "moderation").Scan(&configured); err != nil || configured != 1 {
		t.Fatalf("Discord changed restricted group: enabled=%d err=%v", configured, err)
	}
	post.Set("restricted", "false")
	if w := request(s, "POST", "/owner", post, true); w.Code != http.StatusSeeOther {
		t.Fatalf("unrestrict: %d", w.Code)
	}
	if !s.store.GroupAllowed(guildA, "moderation") {
		t.Fatal("unrestriction did not apply immediately")
	}
}

func TestOwnerDashboardShowsRestrictionAuditOnlyToAuthorizedOwner(t *testing.T) {
	s, _ := testServer(t)
	s.cfg.BotConfig.BotOwnerID = userID
	store, err := storage.Open(filepath.Join(t.TempDir(), "owner-history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	store.ConfigureGuilds(nil, nil, nil)
	s.store = store
	post := url.Values{"csrf": {"csrf"}, "guild": {guildA}, "group": {"party"}, "restricted": {"true"}}
	if w := request(s, "POST", "/owner", post, true); w.Code != http.StatusSeeOther {
		t.Fatalf("set restriction: %d %s", w.Code, w.Body)
	}
	w := request(s, "GET", "/owner?guild="+guildA, nil, true)
	if w.Code != http.StatusOK {
		t.Fatalf("owner history: %d %s", w.Code, w.Body)
	}
	for _, want := range []string{userID, guildA, "party", "Previous", "Allowed", "Restricted"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("history missing %q: %s", want, w.Body)
		}
	}
	s.cfg.BotConfig.BotOwnerID = guildB
	if w := request(s, "GET", "/owner?guild="+guildA, nil, true); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), userID) {
		t.Fatalf("non-owner saw bot restriction history: %d %s", w.Code, w.Body)
	}
}

func TestOwnerPageDistinguishesInheritedRestriction(t *testing.T) {
	s, _ := testServer(t)
	s.cfg.BotConfig.BotOwnerID = userID
	store, err := storage.Open(filepath.Join(t.TempDir(), "owner.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	s.store = store
	registry, err := feature.New(feature.Module{Name: "logs_fixture", Group: "logs"})
	if err != nil {
		t.Fatal(err)
	}
	s.registry = registry
	post := url.Values{"csrf": {"csrf"}, "guild": {guildA}, "group": {"logs"}, "restricted": {"true"}}
	if w := request(s, "POST", "/owner", post, true); w.Code != http.StatusSeeOther {
		t.Fatalf("restrict logs: %d %s", w.Code, w.Body)
	}
	w := request(s, "GET", "/owner?guild="+guildA, nil, true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "จำกัดผ่านกลุ่มหลัก") {
		t.Fatalf("owner page should show inherited restriction separately: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), `name="group" value="member_logs"><input type="hidden" name="restricted" value="true"`) {
		t.Fatal("child control offered to remove a restriction configured only on the parent")
	}
}

func TestOwnerConfiguresTicketArchiveModesIndependently(t *testing.T) {
	s, _ := testServer(t)
	s.cfg.BotConfig.BotOwnerID = userID
	store, err := storage.Open(filepath.Join(t.TempDir(), "owner.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	s.store = store
	s.registry, err = feature.New(feature.Module{Name: "ticket_fixture", Group: "tickets"})
	if err != nil {
		t.Fatal(err)
	}
	const channel, dm, noArchive = "ticket_archive_channel", "ticket_archive_dm", "ticket_archive_no_archive"
	page := request(s, "GET", "/owner?guild="+guildA, nil, true)
	for _, mode := range []string{channel, dm, noArchive} {
		if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `name="group" value="`+mode+`"`) {
			t.Fatalf("missing archive mode %q in owner controls: %d", mode, page.Code)
		}
	}
	post := url.Values{"csrf": {"csrf"}, "guild": {guildA}, "group": {dm}, "restricted": {"true"}}
	if w := request(s, "POST", "/owner", post, true); w.Code != http.StatusSeeOther {
		t.Fatalf("restrict DM archives: %d %s", w.Code, w.Body)
	}
	if store.GroupAllowed(guildA, dm) || !store.GroupAllowed(guildA, channel) || !store.GroupAllowed(guildA, noArchive) || !store.GroupAllowed(guildB, dm) {
		t.Fatal("restriction must affect only DM delivery in Guild A")
	}
	post.Set("group", "ticket_transcripts")
	if w := request(s, "POST", "/owner", post, true); w.Code != http.StatusBadRequest {
		t.Fatalf("retired transcript toggle was accepted: %d", w.Code)
	}
}
