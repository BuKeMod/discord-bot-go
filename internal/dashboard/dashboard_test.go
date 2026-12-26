package dashboard

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/features/admin_module"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/guildsettings"
	"personal-discord-bot/internal/storage"
)

const guildA = "123456789012345678"
const guildB = "223456789012345678"
const userID = "323456789012345678"

type roundTrip func(*http.Request) (int, string)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}
func testServer(t *testing.T) (*Server, *bool) {
	t.Helper()
	store, e := storage.Open(filepath.Join(t.TempDir(), "db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { store.Close() })
	store.ConfigureGuilds([]string{guildA, guildB}, map[string][]string{guildB: {"party", "welcome"}}, nil)
	d, _ := discordgo.New("Bot token")
	admin := true
	d.Client = &http.Client{Transport: roundTrip(func(r *http.Request) (int, string) {
		p := r.URL.Path
		switch {
		case strings.Contains(p, "/guilds/") && strings.HasSuffix(p, "/members/"+userID):
			return 200, `{"roles":["admin"]}`
		case strings.Contains(p, "/guilds/") && strings.HasSuffix(p, "/roles"):
			if admin {
				return 200, `[{"id":"admin","permissions":"8"}]`
			}
			return 200, `[{"id":"admin","permissions":"0"}]`
		case strings.Contains(p, "/guilds/") && !strings.Contains(p, "/members/"):
			g := p[strings.LastIndex(p, "/")+1:]
			return 200, fmt.Sprintf(`{"id":%q,"owner_id":"other"}`, g)
		default:
			return 404, `{}`
		}
	})}
	reg, e := feature.New(feature.Module{Name: "party", Group: "party"})
	if e != nil {
		t.Fatal(e)
	}
	s, e := New(Config{ClientID: "id", ClientSecret: "secret", Port: 8080}, d, store, reg)
	if e != nil {
		t.Fatal(e)
	}
	s.sessions["session"] = loginSession{user: userID, csrf: "csrf", guilds: []oauthGuild{{ID: guildA, Name: "<test>"}, {ID: guildB, Name: "B"}}, expires: time.Now().Add(time.Hour)}
	return s, &admin
}
func request(s *Server, method, path string, values url.Values, withSession bool) *httptest.ResponseRecorder {
	var body io.Reader
	if values != nil {
		body = strings.NewReader(values.Encode())
	}
	r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, body)
	if values != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if withSession {
		r.AddCookie(&http.Cookie{Name: "dashboard_session", Value: "session"})
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func TestModuleSearchPagesPreserveFilters(t *testing.T) {
	s, _ := testServer(t)
	var mods []feature.Module
	for n := 25; n >= 0; n-- {
		id := fmt.Sprintf("plugin.%02d", n)
		mods = append(mods, feature.Module{Name: id, Descriptor: feature.Descriptor{ID: id, Category: "Tools", Keywords: []string{"ค้นหา"}}})
	}
	mods = append(mods, feature.Module{Name: "extra", Descriptor: feature.Descriptor{ID: "extra", Category: "Tools"}})
	reg, err := feature.New(mods...)
	if err != nil {
		t.Fatal(err)
	}
	s.registry = reg
	path := "/guild/" + guildA + "/modules"
	query := url.Values{"search": {"missing ค้น"}, "category": {"tools"}}
	var names []string
	for page := 1; page <= 3; page++ {
		query.Set("page", fmt.Sprint(page))
		w := request(s, "GET", path+"?"+query.Encode(), nil, true)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "คีย์เวิร์ด ค้นหา") || !strings.Contains(body, fmt.Sprintf("หน้า %d/3", page)) || !strings.Contains(body, `name="search" value="missing ค้น"`) {
			t.Fatal(w.Code, body[:min(len(body), 400)])
		}
		for _, part := range strings.Split(body, "<h2>")[1:] {
			name, _, _ := strings.Cut(part, "</h2>")
			names = append(names, name)
		}
	}
	if len(names) != 26 {
		t.Fatal(names)
	}
	for i, name := range names {
		if name != fmt.Sprintf("plugin.%02d", i) {
			t.Fatal(names)
		}
	}
	s.registry, err = feature.New(feature.Module{Name: "party", Group: "party"}, feature.Module{Name: "logs", Group: "logs"})
	if err != nil {
		t.Fatal(err)
	}
	body := request(s, "GET", "/guild/"+guildB+"/modules?status=restricted&search=++", nil, true).Body.String()
	if !strings.Contains(body, "จำกัดโดยเจ้าของบอท") || strings.Contains(body, `name="module"`) {
		t.Error("expected only restricted groups")
	}
}

func TestModulesGroupMembersAndShowSuspendedOptIn(t *testing.T) {
	s, _ := testServer(t)
	reg, err := feature.New(feature.Module{Name: "party", Group: "party"}, feature.Module{Name: "Alpha", Group: "logs"}, feature.Module{Name: "Beta", Group: "logs"}, feature.Module{Name: "AlwaysOn", Group: "logs", AlwaysEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	s.registry = reg
	path := "/guild/" + guildB + "/modules"
	for _, change := range []url.Values{
		{"csrf": {"csrf"}, "module": {"member_logs"}, "enabled": {"true"}, "version": {"0"}},
		{"csrf": {"csrf"}, "module": {"logs"}, "enabled": {"false"}, "confirm": {"yes"}, "version": {"0"}},
	} {
		if w := request(s, "POST", path, change, true); w.Code != 303 {
			t.Fatal(w.Code, w.Body)
		}
	}
	w := request(s, "GET", path, nil, true)
	body := w.Body.String()
	if strings.Count(body, "Disabled") != 2 {
		t.Fatal("expected disabled logs and message opt-in")
	}
	for _, want := range []string{"Alpha", "Beta", "Suspended", "<h2>นัดเล่นเกม</h2>", `name="module" value="member_logs"`, `name="module" value="message_logs"`, `name="module" value="logs"`} {
		if strings.Count(body, want) != 1 {
			t.Errorf("missing or repeated %q", want)
		}
	}
	if !strings.Contains(body, "จำกัดโดยเจ้าของบอท") {
		t.Error("no restriction notice")
	}
	if w.Code != 200 || strings.Contains(body, "AlwaysOn") || strings.Contains(body, `name="module" value="party"`) {
		t.Fatalf("unexpected module controls: %d", w.Code)
	}
}

func TestAuthorizationCSRFAndRestrictions(t *testing.T) {
	s, admin := testServer(t)
	path := "/guild/" + guildA + "/modules"
	if w := request(s, "GET", path, nil, false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := request(s, "GET", "/", nil, true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "&lt;test&gt;") {
		t.Fatalf("home %d %s", w.Code, w.Body)
	}
	if w := request(s, "GET", path, nil, true); w.Code != 200 || !strings.Contains(w.Body.String(), "party") {
		t.Fatalf("modules page %d %s", w.Code, w.Body)
	}
	values := url.Values{"module": {"party"}, "enabled": {"false"}, "confirm": {"yes"}, "version": {"0"}}
	if w = request(s, "POST", path, values, true); w.Code != 403 {
		t.Fatalf("csrf %d", w.Code)
	}
	values.Set("csrf", "csrf")
	if w = request(s, "POST", path, values, true); w.Code != 303 {
		t.Fatalf("set %d %s", w.Code, w.Body)
	}
	enabled, e := s.store.ModuleEnabled(context.Background(), guildA, "party")
	if e != nil || enabled {
		t.Fatalf("module %v %v", enabled, e)
	}
	if w = request(s, "POST", "/guild/"+guildB+"/modules", values, true); w.Code != 400 {
		t.Fatalf("owner restriction %d", w.Code)
	}
	if w = request(s, "GET", "/guild/"+guildB+"/welcome", nil, true); w.Code != 403 {
		t.Fatalf("owner welcome restriction %d", w.Code)
	}
	*admin = false
	if w = request(s, "GET", path, nil, true); w.Code != 403 {
		t.Fatalf("revoked %d", w.Code)
	}
	if w = request(s, "POST", path, values, true); w.Code != 403 {
		t.Fatalf("revoked write %d", w.Code)
	}
	r := httptest.NewRequest("GET", "http://evil.example/", nil)
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("host %d", w.Code)
	}
}

func TestBulkModulePreviewBindingAndApply(t *testing.T) {
	s, _ := testServer(t)
	ctx := context.Background()
	var stopped []string
	reg, err := feature.New(feature.Module{Name: "party", Group: "party", GroupDisabled: func(guild string) {
		stopped = append(stopped, guild)
	}})
	if err != nil {
		t.Fatal(err)
	}
	s.registry = reg
	if err := guildsettings.SetModule(ctx, s.store, s.registry, guildA, "party", true); err != nil {
		t.Fatal(err)
	}
	path := "/guild/" + guildA + "/modules"
	previewValues := url.Values{"csrf": {"csrf"}, "bulk_action": {"preview"}, "target": {"false"}, "search": {"party"}}
	w := request(s, "POST", path, previewValues, true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "จะเปลี่ยน 1") || !strings.Contains(w.Body.String(), "party") || !strings.Contains(w.Body.String(), "session") {
		t.Fatalf("preview %d %s", w.Code, w.Body)
	}
	var token string
	for value, binding := range s.bulk {
		if binding.guild == guildA {
			token = value
		}
	}
	if token == "" {
		t.Fatal("missing server-held preview")
	}
	// A different login session for the same user cannot confirm this preview.
	s.sessions["other-session"] = s.sessions["session"]
	values := url.Values{"csrf": {"csrf"}, "bulk_action": {"confirm"}, "preview": {token}}
	other := httptest.NewRequest("POST", "http://127.0.0.1:8080"+path, strings.NewReader(values.Encode()))
	values.Set("preview", token)
	other.Body = io.NopCloser(strings.NewReader(values.Encode()))
	other.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	other.AddCookie(&http.Cookie{Name: "dashboard_session", Value: "other-session"})
	out := httptest.NewRecorder()
	s.ServeHTTP(out, other)
	if out.Code != http.StatusConflict {
		t.Fatalf("foreign session %d %s", out.Code, out.Body)
	}
	// The rejected attempt consumes its server-held binding. Create a fresh one
	// before checking the CSRF gate and successful application.
	w = request(s, "POST", path, previewValues, true)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	for value, binding := range s.bulk {
		if binding.guild == guildA {
			token = value
		}
	}
	values.Set("preview", token)
	// Missing CSRF is rejected before a confirmation is consumed.
	values.Del("csrf")
	if w = request(s, "POST", path, values, true); w.Code != http.StatusForbidden {
		t.Fatalf("csrf %d", w.Code)
	}
	values.Set("csrf", "csrf")
	if w = request(s, "POST", path, values, true); w.Code != http.StatusSeeOther {
		t.Fatalf("confirm %d %s", w.Code, w.Body)
	}
	enabled, err := s.store.ModuleEnabled(ctx, guildA, "party")
	if err != nil || enabled {
		t.Fatalf("module %v %v", enabled, err)
	}
	if w = request(s, "POST", path, values, true); w.Code != http.StatusConflict {
		t.Fatalf("repeat confirmation %d", w.Code)
	}
	if len(stopped) != 1 || stopped[0] != guildA {
		t.Fatalf("expected one committed disable notification for Guild A, got %v", stopped)
	}
}

func TestBulkModuleRejectsConcurrentTransitionWithoutPartialWrite(t *testing.T) {
	s, _ := testServer(t)
	ctx := context.Background()
	reg, err := feature.New(admin_module.New(feature.Dependencies{Store: s.store}), feature.Module{Name: "party", Group: "party"}, feature.Module{Name: "chat", Group: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	s.registry = reg
	for _, key := range []string{"party", "chat"} {
		if err := guildsettings.SetModule(ctx, s.store, s.registry, guildA, key, true); err != nil {
			t.Fatal(err)
		}
	}
	path := "/guild/" + guildA + "/modules"
	previewValues := url.Values{"csrf": {"csrf"}, "bulk_action": {"preview"}, "target": {"false"}}
	w := request(s, "POST", path, previewValues, true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "จะเปลี่ยน 2") {
		t.Fatalf("preview %d %s", w.Code, w.Body)
	}
	var token string
	for value, binding := range s.bulk {
		if binding.guild == guildA {
			token = value
		}
	}
	if token == "" {
		t.Fatal("missing preview token")
	}
	discord, err := discordgo.New("Bot fixture")
	if err != nil {
		t.Fatal(err)
	}
	var reply string
	discord.Client.Transport = roundTrip(func(r *http.Request) (int, string) {
		body, _ := io.ReadAll(r.Body)
		reply = string(body)
		return http.StatusNoContent, ""
	})
	click := func(id string, selected ...string) {
		t.Helper()
		interaction := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID: "fixture", Token: "fixture", GuildID: guildA, Type: discordgo.InteractionMessageComponent,
			Member: &discordgo.Member{User: &discordgo.User{ID: userID}, Permissions: discordgo.PermissionAdministrator},
			Data:   discordgo.MessageComponentInteractionData{CustomID: id, Values: selected},
		}}
		if err := reg.ExecuteComponent(ctx, discord, interaction); err != nil {
			t.Fatal(err)
		}
	}
	click("module_bulk_start:off")
	for _, want := range []string{"จะเปลี่ยน 2", "นัดเล่นเกม", "chat"} {
		if !strings.Contains(reply, want) || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("Discord and dashboard previews disagree on %q", want)
		}
	}
	// Drive the real Discord controls through ON → OFF → ON after the web preview.
	for _, target := range []string{"off", "on"} {
		click("module_toggle_select", "party")
		button := regexp.MustCompile(`module_set:` + target + `:[^" ]+`).FindString(reply)
		if button == "" {
			t.Fatalf("missing Discord confirmation for %s", target)
		}
		click(button)
	}
	confirm := url.Values{"csrf": {"csrf"}, "bulk_action": {"confirm"}, "preview": {token}}
	w = request(s, "POST", path, confirm, true)
	if w.Code != http.StatusConflict {
		t.Fatalf("stale confirmation %d %s", w.Code, w.Body)
	}
	for _, key := range []string{"party", "chat"} {
		enabled, err := s.store.ModuleEnabled(ctx, guildA, key)
		if err != nil || !enabled {
			t.Fatalf("partial write for %s: enabled=%v err=%v", key, enabled, err)
		}
	}
}

func TestUnauthorizedGuildCannotReadOrWriteGuildSettings(t *testing.T) {
	s, admin := testServer(t)
	*admin = false
	path := "/guild/" + guildB + "/modules"
	if w := request(s, http.MethodGet, path, nil, true); w.Code != http.StatusForbidden {
		t.Fatalf("cross-guild read was not denied: %d", w.Code)
	}
	enabledBefore, err := s.store.ModuleEnabled(context.Background(), guildB, "utility")
	if err != nil || !enabledBefore {
		t.Fatalf("bad isolation fixture: %v %v", enabledBefore, err)
	}
	values := url.Values{"csrf": {"csrf"}, "module": {"utility"}, "enabled": {"false"}}
	if w := request(s, http.MethodPost, path, values, true); w.Code != http.StatusForbidden {
		t.Fatalf("cross-guild write was not denied: %d", w.Code)
	}
	enabledAfter, err := s.store.ModuleEnabled(context.Background(), guildB, "utility")
	if err != nil || !enabledAfter {
		t.Fatalf("denied write changed guild state: %v %v", enabledAfter, err)
	}
}

func TestDashboardModuleChangesRejectStaleVersionAndKeepFilters(t *testing.T) {
	s, _ := testServer(t)
	path := "/guild/" + guildA + "/modules?search=party&page=1"
	if w := request(s, http.MethodGet, path, nil, true); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `name="version" value="0"`) {
		t.Fatalf("module form did not include its current version: %d", w.Code)
	}
	change := url.Values{"csrf": {"csrf"}, "module": {"party"}, "enabled": {"false"}, "confirm": {"yes"}, "version": {"0"}}
	if w := request(s, http.MethodPost, path, change, true); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/guild/"+guildA+"/modules?page=1&search=party" {
		t.Fatalf("toggle did not preserve page filters: %d, %s", w.Code, w.Header().Get("Location"))
	}
	if w := request(s, http.MethodPost, path, change, true); w.Code != http.StatusSeeOther {
		t.Fatalf("retry at target: %d %s", w.Code, w.Body)
	}
	change.Set("enabled", "true")
	change.Set("version", "1")
	if w := request(s, http.MethodPost, path, change, true); w.Code != http.StatusSeeOther {
		t.Fatalf("current view re-enable: %d %s", w.Code, w.Body)
	}
	change.Set("enabled", "false")
	change.Set("version", "0")
	if w := request(s, http.MethodPost, path, change, true); w.Code != http.StatusConflict {
		t.Fatalf("old view could change group after off-on cycle: %d %s", w.Code, w.Body)
	}
	change.Del("version")
	if w := request(s, http.MethodPost, path, change, true); w.Code != http.StatusBadRequest {
		t.Fatalf("POST without a displayed version: %d %s", w.Code, w.Body)
	}
}
func TestOAuthStateAndLogout(t *testing.T) {
	s, _ := testServer(t)
	s.oauth.client = &http.Client{Transport: roundTrip(func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/api/v10/oauth2/token":
			return 200, `{"access_token":"token","token_type":"Bearer"}`
		case "/api/v10/users/@me":
			return 200, `{"id":"` + userID + `"}`
		case "/api/v10/users/@me/guilds":
			return 200, `[{"id":"` + guildA + `","name":"A"}]`
		default:
			return 404, `{}`
		}
	})}
	start := request(s, "GET", "/login", nil, false)
	if start.Code != 302 {
		t.Fatal(start.Code)
	}
	loc, e := url.Parse(start.Header().Get("Location"))
	if e != nil {
		t.Fatal(e)
	}
	state := loc.Query().Get("state")
	var stateCookie *http.Cookie
	for _, c := range start.Result().Cookies() {
		if c.Name == "dashboard_oauth" {
			stateCookie = c
		}
	}
	if stateCookie == nil || state == "" {
		t.Fatal("missing state")
	}
	callback := func(st string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://127.0.0.1:8080/oauth/callback?state="+url.QueryEscape(st)+"&code=code", nil)
		r.AddCookie(stateCookie)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if w := callback("wrong"); w.Code != 400 {
		t.Fatal(w.Code)
	}
	w := callback(state)
	if w.Code != 303 {
		t.Fatalf("callback %d %s", w.Code, w.Body)
	}
	if w := callback(state); w.Code != 400 {
		t.Fatalf("replay %d", w.Code)
	}
	var sessCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "dashboard_session" {
			sessCookie = c
		}
	}
	if sessCookie == nil || !sessCookie.HttpOnly {
		t.Fatal("missing session cookie")
	}
	session := s.sessions[sessCookie.Value]
	if session.user != userID {
		t.Fatal("wrong user")
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:8080/logout", strings.NewReader(url.Values{"csrf": {session.csrf}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(sessCookie)
	out := httptest.NewRecorder()
	s.ServeHTTP(out, r)
	if out.Code != 303 {
		t.Fatal(out.Code)
	}
	if _, ok := s.sessions[sessCookie.Value]; ok {
		t.Fatal("session not deleted")
	}
}
