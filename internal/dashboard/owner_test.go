package dashboard

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"personal-discord-bot/internal/config"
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
