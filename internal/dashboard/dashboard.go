// Package dashboard serves the optional, local-only administration interface.
package dashboard

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/guildsettings"
	"personal-discord-bot/internal/storage"
)

type Config struct {
	ClientID, ClientSecret string
	Port                   int
	BotID                  string
	BotConfig              config.Config
	Ready                  func(context.Context) error
}
type loginSession struct {
	user    string
	guilds  []oauthGuild
	csrf    string
	expires time.Time
}
type pendingLogin struct{ expires time.Time }
type bulkConfirmation struct {
	user    string
	session string
	guild   string
	filter  guildsettings.ModuleFilter
	target  bool
	preview guildsettings.BulkPreview
	expires time.Time
}
type Server struct {
	cfg      Config
	discord  *discordgo.Session
	store    *storage.Store
	registry *feature.Registry
	oauth    *oauthClient
	mu       sync.Mutex
	sessions map[string]loginSession
	pending  map[string]pendingLogin
	bulk     map[string]bulkConfirmation
	host     string
}

func New(cfg Config, discord *discordgo.Session, store *storage.Store, registry *feature.Registry) (*Server, error) {
	if cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.Port < 1 || cfg.Port > 65535 || discord == nil || store == nil || registry == nil {
		return nil, errors.New("dashboard requires client ID, client secret, port, Discord, storage and registry")
	}
	host := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port))
	return &Server{cfg: cfg, discord: discord, store: store, registry: registry, oauth: newOAuth(cfg.ClientID, cfg.ClientSecret, "http://"+host+"/oauth/callback"), sessions: map[string]loginSession{}, pending: map[string]pendingLogin{}, bulk: map[string]bulkConfirmation{}, host: host}, nil
}
func (s *Server) Listen() (*http.Server, error) {
	ln, err := net.Listen("tcp4", s.host)
	if err != nil {
		return nil, err
	}
	server := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
	go func() { _ = server.Serve(ln) }()
	return server, nil
}
func randomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
func cookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: maxAge})
}
func (s *Server) cleanup(now time.Time) {
	for k, v := range s.sessions {
		if !now.Before(v.expires) {
			delete(s.sessions, k)
		}
	}
	for k, v := range s.pending {
		if !now.Before(v.expires) {
			delete(s.pending, k)
		}
	}
	for k, v := range s.bulk {
		if !now.Before(v.expires) {
			delete(s.bulk, k)
		}
	}
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if r.Host != s.host {
		http.Error(w, "invalid host", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	if r.URL.Path == "/style.css" && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		fmt.Fprint(w, style)
		return
	}
	if r.URL.Path == "/login" && r.Method == http.MethodGet {
		s.login(w, r)
		return
	}
	if r.URL.Path == "/oauth/callback" && r.Method == http.MethodGet {
		s.callback(w, r)
		return
	}
	sess, ok := s.session(r)
	if !ok {
		if r.URL.Path == "/" && r.Method == http.MethodGet {
			render(w, "login", page{})
			return
		}
		http.Error(w, "กรุณาเข้าสู่ระบบ", http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil || subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf")), []byte(sess.csrf)) != 1 {
			http.Error(w, "invalid request", http.StatusForbidden)
			return
		}
	}
	if r.URL.Path == "/logout" && r.Method == http.MethodPost {
		c, _ := r.Cookie("dashboard_session")
		s.mu.Lock()
		delete(s.sessions, c.Value)
		s.mu.Unlock()
		cookie(w, "dashboard_session", "", -1)
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if r.URL.Path == "/" && r.Method == http.MethodGet {
		s.home(w, r, sess)
		return
	}
	if r.URL.Path == "/owner" {
		if !s.isBotOwner(sess) {
			http.Error(w, "เฉพาะเจ้าของบอท", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost {
			s.setOwnerRestriction(w, r, sess)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		s.owner(w, r, sess)
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) != 3 || parts[0] != "guild" || !config.Snowflake(parts[1]) {
		http.NotFound(w, r)
		return
	}
	guildID := parts[1]
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if !s.authorized(ctx, sess.user, guildID) {
		http.Error(w, "ไม่สามารถยืนยันสิทธิ์ในเซิร์ฟเวอร์นี้", http.StatusForbidden)
		return
	}
	switch {
	case parts[2] == "overview" && r.Method == http.MethodGet:
		s.overview(w, r, ctx, sess, guildID)
	case parts[2] == "modules" && r.Method == http.MethodGet:
		s.modules(w, r, ctx, sess, guildID)
	case parts[2] == "modules" && r.Method == http.MethodPost:
		if r.PostForm.Get("bulk_action") != "" {
			s.bulkModule(w, r, ctx, sess, guildID)
		} else {
			s.setModule(w, r, ctx, guildID)
		}
	case parts[2] == "welcome" && (r.Method == http.MethodGet || r.Method == http.MethodPost):
		if !s.welcomeAllowed(guildID) {
			http.Error(w, "ไม่สามารถตั้งค่าระบบต้อนรับได้", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodGet {
			s.welcome(w, r, ctx, sess, guildID)
		} else {
			s.setWelcome(w, r, ctx, guildID)
		}
	default:
		http.NotFound(w, r)
	}
}

type ownerToggle struct {
	Key, Name, Description string
	Restriction            storage.GroupRestriction
}

func ownerRestrictionOptions(registry *feature.Registry) []ownerToggle {
	var options []ownerToggle
	for _, group := range guildsettings.ModuleOptions(registry) {
		options = append(options, ownerToggle{Key: group.Key, Name: group.Name, Description: group.Description})
		if group.Key == "tickets" {
			options = append(options,
				ownerToggle{Key: storage.TicketArchiveChannelRestriction, Name: "Ticket · เก็บประวัติในห้องส่วนตัว", Description: "จำกัดการปิด Ticket ที่ส่งประวัติไปยังห้องส่วนตัว"},
				ownerToggle{Key: storage.TicketArchiveDMRestriction, Name: "Ticket · ส่งประวัติทาง DM", Description: "จำกัดทั้งประวัติหลักและสำเนาที่ส่งถึงผู้เปิด Ticket ทาง DM"},
				ownerToggle{Key: storage.TicketArchiveNoArchiveRestriction, Name: "Ticket · ลบโดยไม่เก็บประวัติ", Description: "จำกัดการปิด Ticket ที่ลบห้องโดยไม่ส่งประวัติ"},
			)
		}
	}
	return options
}

func (s *Server) owner(w http.ResponseWriter, r *http.Request, session loginSession) {
	guild := r.URL.Query().Get("guild")
	if guild != "" && !config.Snowflake(guild) {
		http.Error(w, "รหัสเซิร์ฟเวอร์ไม่ถูกต้อง", http.StatusBadRequest)
		return
	}
	var groups []ownerToggle
	if guild != "" {
		restrictions := s.store.GuildGroupRestrictions(guild)
		groups = ownerRestrictionOptions(s.registry)
		for i := range groups {
			groups[i].Restriction = restrictions[groups[i].Key]
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	audit, err := s.store.GuildModuleRestrictionAudit(ctx, guild, 100)
	if err != nil {
		http.Error(w, "restriction history unavailable", http.StatusInternalServerError)
		return
	}
	render(w, "owner", page{CSRF: session.csrf, OwnerGroups: groups, OwnerGuild: guild, OwnerAudit: audit})
}

func (s *Server) setOwnerRestriction(w http.ResponseWriter, r *http.Request, session loginSession) {
	guild, group, value := r.PostForm.Get("guild"), r.PostForm.Get("group"), r.PostForm.Get("restricted")
	if !config.Snowflake(guild) || (value != "true" && value != "false") {
		http.Error(w, "invalid restriction", http.StatusBadRequest)
		return
	}
	valid := false
	for _, option := range ownerRestrictionOptions(s.registry) {
		if option.Key == group {
			valid = true
			break
		}
	}
	if !valid {
		http.Error(w, "invalid group", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := s.store.SetGuildModuleRestriction(ctx, session.user, guild, group, value == "true"); err != nil {
		http.Error(w, "restriction could not be saved", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/owner?guild="+url.QueryEscape(guild), http.StatusSeeOther)
}
func (s *Server) session(r *http.Request) (loginSession, bool) {
	c, e := r.Cookie("dashboard_session")
	if e != nil {
		return loginSession{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanup(time.Now())
	v, ok := s.sessions[c.Value]
	return v, ok
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	state, err := randomToken()
	if err != nil {
		http.Error(w, "login unavailable", 500)
		return
	}
	s.mu.Lock()
	s.cleanup(time.Now())
	if len(s.pending) >= 1024 {
		s.mu.Unlock()
		http.Error(w, "busy", 503)
		return
	}
	s.pending[state] = pendingLogin{time.Now().Add(5 * time.Minute)}
	s.mu.Unlock()
	cookie(w, "dashboard_oauth", state, 300)
	http.Redirect(w, r, s.oauth.authorizeURL(state), http.StatusFound)
}
func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie("dashboard_oauth")
	state := r.URL.Query().Get("state")
	cookie(w, "dashboard_oauth", "", -1)
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(state)) != 1 {
		http.Error(w, "invalid login state", 400)
		return
	}
	s.mu.Lock()
	s.cleanup(time.Now())
	_, ok := s.pending[state]
	delete(s.pending, state)
	s.mu.Unlock()
	if !ok {
		http.Error(w, "expired login", 400)
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "login cancelled", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	user, guilds, err := s.oauth.identity(ctx, code)
	if err != nil {
		http.Error(w, "Discord login failed", 502)
		return
	}
	id, e1 := randomToken()
	csrf, e2 := randomToken()
	if e1 != nil || e2 != nil {
		http.Error(w, "login unavailable", 500)
		return
	}
	s.mu.Lock()
	s.cleanup(time.Now())
	if len(s.sessions) >= 1024 {
		s.mu.Unlock()
		http.Error(w, "busy", 503)
		return
	}
	s.sessions[id] = loginSession{user: user, guilds: guilds, csrf: csrf, expires: time.Now().Add(8 * time.Hour)}
	s.mu.Unlock()
	cookie(w, "dashboard_session", id, 8*60*60)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// authorized fetches current membership and roles on every guild request. A failed
// Discord request denies access, including when the bot leaves the guild.
func (s *Server) authorized(ctx context.Context, user, guild string) bool {
	if !s.store.GuildAllowed(guild) {
		return false
	}
	g, err := s.discord.Guild(guild, discordgo.WithContext(ctx))
	if err != nil || g == nil || g.ID != guild {
		return false
	}
	member, err := s.discord.GuildMember(guild, user, discordgo.WithContext(ctx))
	if err != nil || member == nil {
		return false
	}
	if g.OwnerID == user {
		return true
	}
	roles, err := s.discord.GuildRoles(guild, discordgo.WithContext(ctx))
	if err != nil {
		return false
	}
	assigned := map[string]bool{guild: true}
	for _, id := range member.Roles {
		assigned[id] = true
	}
	for _, role := range roles {
		if role != nil && assigned[role.ID] && role.Permissions&discordgo.PermissionAdministrator != 0 {
			return true
		}
	}
	return false
}
func (s *Server) isBotOwner(session loginSession) bool {
	return config.Snowflake(session.user) && session.user == s.cfg.BotConfig.BotOwnerID
}

func (s *Server) home(w http.ResponseWriter, r *http.Request, session loginSession) {
	p := page{CSRF: session.csrf, BotOwner: s.isBotOwner(session)}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	for _, g := range session.guilds {
		if s.authorized(ctx, session.user, g.ID) {
			p.Guilds = append(p.Guilds, g)
		}
	}
	render(w, "home", p)
}
func (s *Server) overview(w http.ResponseWriter, r *http.Request, ctx context.Context, session loginSession, guild string) {
	p := page{CSRF: session.csrf, Guild: guild, Ready: "ไม่ทราบ"}
	if s.cfg.Ready != nil {
		if s.cfg.Ready(ctx) == nil {
			p.Ready = "พร้อม"
		} else {
			p.Ready = "ยังไม่พร้อม"
		}
	}
	p.WelcomeAllowed = s.welcomeAllowed(guild)
	if p.WelcomeAllowed {
		wlc, err := s.store.Welcome(ctx, guild)
		if err != nil {
			http.Error(w, "อ่านข้อมูลไม่ได้", 500)
			return
		}
		p.Welcome = wlc
		if !s.cfg.BotConfig.WelcomeEnabled && !s.cfg.BotConfig.MemberLogsEnabled {
			p.Warning = "ยังไม่ได้เปิด Server Members Intent สำหรับระบบต้อนรับ"
		} else if wlc.Channel == "" {
			p.Warning = "ยังไม่ได้เลือกห้องต้อนรับ"
		}
	}
	var visible []feature.Module
	for _, m := range s.registry.Catalog() {
		if m.Health != nil && (m.Group == "" || s.store.GroupAllowed(guild, m.Group)) {
			visible = append(visible, m)
			if len(visible) == 20 {
				break
			}
		}
	}
	reports := guildsettings.HealthPage(ctx, s.store, s.registry, s.discord, guild, visible, r.URL.Query().Get("refresh") == "1")
	for _, m := range visible {
		report := reports[m.Descriptor.ID]
		p.Reports = append(p.Reports, healthView{Name: m.Descriptor.Name, State: report.State, Detail: report.Detail})
	}
	render(w, "overview", p)
}
func (s *Server) modules(w http.ResponseWriter, r *http.Request, ctx context.Context, session loginSession, guild string) {
	query := r.URL.Query()
	filter := guildsettings.ModuleFilter{Search: query.Get("search"), Category: query.Get("category"), Status: strings.ToLower(strings.TrimSpace(query.Get("status")))}
	groups, err := guildsettings.SelectModules(ctx, s.store, s.registry, guild, filter)
	if err != nil {
		http.Error(w, "อ่านข้อมูลไม่ได้", 500)
		return
	}
	const size = 10
	pages := max(1, (len(groups)+size-1)/size)
	number, _ := strconv.Atoi(query.Get("page"))
	number = max(1, min(number, pages))
	p := page{CSRF: session.csrf, Guild: guild, Modules: groups[(number-1)*size : min(number*size, len(groups))], WelcomeAllowed: s.welcomeAllowed(guild),
		Filter: filter, Number: number, Pages: pages, Total: len(groups), Prev: number - 1, Next: number + 1}
	guildsettings.AssessPage(ctx, s.registry, s.discord, guild, p.Modules, query.Get("refresh") == "1")
	render(w, "modules", p)
}
func (s *Server) bulkModule(w http.ResponseWriter, r *http.Request, ctx context.Context, session loginSession, guild string) {
	switch r.PostForm.Get("bulk_action") {
	case "preview":
		target, err := strconv.ParseBool(r.PostForm.Get("target"))
		if err != nil {
			http.Error(w, "invalid target", http.StatusBadRequest)
			return
		}
		filter := guildsettings.ModuleFilter{Search: r.PostForm.Get("search"), Category: r.PostForm.Get("category"), Status: strings.ToLower(strings.TrimSpace(r.PostForm.Get("status")))}
		preview, err := guildsettings.PreviewBulk(ctx, s.store, s.registry, guild, filter, target)
		if err != nil {
			http.Error(w, "อ่านข้อมูลไม่ได้", http.StatusInternalServerError)
			return
		}
		token, err := randomToken()
		if err != nil {
			http.Error(w, "preview unavailable", http.StatusInternalServerError)
			return
		}
		s.mu.Lock()
		s.cleanup(time.Now())
		if len(s.bulk) >= 1024 {
			s.mu.Unlock()
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		cookie, _ := r.Cookie("dashboard_session")
		s.bulk[token] = bulkConfirmation{user: session.user, session: cookie.Value, guild: guild, filter: filter, target: target, preview: preview, expires: time.Now().Add(10 * time.Minute)}
		s.mu.Unlock()
		p := page{CSRF: session.csrf, Guild: guild, Filter: filter, Bulk: &preview, BulkToken: token, BulkTarget: target}
		if target {
			groups, err := guildsettings.SelectModules(ctx, s.store, s.registry, guild, filter)
			if err != nil {
				http.Error(w, "อ่านข้อมูลไม่ได้", http.StatusInternalServerError)
				return
			}
			for _, group := range groups {
				if group.Key == "logs" && !group.Enabled {
					for _, optIn := range group.OptIns {
						if optIn.Allowed && optIn.Enabled {
							p.BulkEffects = append(p.BulkEffects, optIn.Name)
						}
					}
				}
			}
		}
		render(w, "bulk-preview", p)
	case "confirm":
		token := r.PostForm.Get("preview")
		s.mu.Lock()
		binding, ok := s.bulk[token]
		if ok {
			delete(s.bulk, token)
		}
		s.mu.Unlock()
		cookie, _ := r.Cookie("dashboard_session")
		if token == "" || !ok || binding.user != session.user || binding.session != cookie.Value || binding.guild != guild || !time.Now().Before(binding.expires) {
			http.Error(w, "การยืนยันหมดอายุหรือไม่ถูกต้อง กรุณาสร้างภาพรวมใหม่", http.StatusConflict)
			return
		}
		if err := guildsettings.ApplyBulk(ctx, s.store, s.registry, guild, binding.filter, binding.preview, binding.target); err != nil {
			if errors.Is(err, guildsettings.ErrBulkMembershipChanged) || errors.Is(err, guildsettings.ErrStaleModuleVersion) {
				http.Error(w, "การตั้งค่ามีการเปลี่ยนแปลง กรุณาสร้างภาพรวมและยืนยันใหม่", http.StatusConflict)
				return
			}
			http.Error(w, "บันทึกไม่ได้", http.StatusBadRequest)
			return
		}
		next := "/guild/" + guild + "/modules"
		q := binding.filter
		if q.Search != "" || q.Category != "" || q.Status != "" {
			next += "?" + url.Values{"search": {q.Search}, "category": {q.Category}, "status": {q.Status}}.Encode()
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
	default:
		http.Error(w, "invalid bulk action", http.StatusBadRequest)
	}
}
func (s *Server) setModule(w http.ResponseWriter, r *http.Request, ctx context.Context, guild string) {
	v := r.PostForm.Get("enabled")
	if v != "true" && v != "false" {
		http.Error(w, "invalid value", 400)
		return
	}
	if v == "false" && r.PostForm.Get("confirm") != "yes" {
		http.Error(w, "confirmation required", 400)
		return
	}
	version, err := strconv.ParseInt(r.PostForm.Get("version"), 10, 64)
	if err != nil || version < 0 {
		http.Error(w, "กรุณาโหลดหน้าการตั้งค่าใหม่ก่อนบันทึก", http.StatusBadRequest)
		return
	}
	err = guildsettings.SetModuleAtVersion(ctx, s.store, s.registry, guild, r.PostForm.Get("module"), v == "true", version)
	if errors.Is(err, guildsettings.ErrStaleModuleVersion) {
		http.Error(w, "การตั้งค่ากลุ่มนี้มีการเปลี่ยนแปลง กรุณาโหลดหน้าใหม่แล้วลองอีกครั้ง", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "บันทึกไม่ได้", 400)
		return
	}
	next := "/guild/" + guild + "/modules"
	query := r.URL.Query()
	query.Del("refresh")
	if len(query) > 0 {
		next += "?" + query.Encode()
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}
func (s *Server) welcomeAllowed(guild string) bool {
	m, ok := s.registry.LookupFeature("welcome")
	return ok && m.Settings != nil && m.Group == "welcome" && s.store.GroupAllowed(guild, "welcome")
}

func (s *Server) welcome(w http.ResponseWriter, r *http.Request, ctx context.Context, session loginSession, guild string) {
	val, err := s.store.Welcome(ctx, guild)
	if err != nil {
		http.Error(w, "อ่านข้อมูลไม่ได้", 500)
		return
	}
	channels, err := s.discord.GuildChannels(guild, discordgo.WithContext(ctx))
	if err != nil {
		http.Error(w, "อ่านห้องไม่ได้", 502)
		return
	}
	p := page{CSRF: session.csrf, Guild: guild, Welcome: val, WelcomeAllowed: true}
	if !s.cfg.BotConfig.WelcomeEnabled && !s.cfg.BotConfig.MemberLogsEnabled {
		p.Warning = "ต้องเปิด Server Members Intent และเริ่มบอทใหม่ก่อนจึงส่งข้อความได้"
	}
	for _, c := range channels {
		if c != nil && c.GuildID == guild && c.Type == discordgo.ChannelTypeGuildText {
			p.Channels = append(p.Channels, c)
		}
	}
	render(w, "welcome", p)
}
func (s *Server) setWelcome(w http.ResponseWriter, r *http.Request, ctx context.Context, guild string) {
	message := r.PostForm.Get("message")
	if utf8.RuneCountInString(message) > 1500 {
		http.Error(w, "ข้อความยาวเกิน 1500 ตัวอักษร", 400)
		return
	}
	old := storage.Welcome{Channel: r.PostForm.Get("old_channel"), Message: r.PostForm.Get("old_message")}
	ok, err := guildsettings.SetWelcomeIfUnchanged(ctx, s.store, s.discord, s.cfg.BotID, guild, r.PostForm.Get("channel"), message, old)
	if err != nil {
		http.Error(w, "บันทึกไม่ได้ ตรวจห้องและสิทธิ์บอท", 400)
		return
	}
	if !ok {
		http.Error(w, "การตั้งค่าถูกเปลี่ยนแล้ว กรุณาโหลดหน้าใหม่", http.StatusConflict)
		return
	}
	s.registry.InvalidateHealth(guild, "welcome")
	http.Redirect(w, r, "/guild/"+guild+"/welcome", http.StatusSeeOther)
}

type healthView struct{ Name, State, Detail string }
type page struct {
	BotOwner                         bool
	CSRF, Guild, Ready, Warning      string
	OwnerGuild                       string
	OwnerGroups                      []ownerToggle
	OwnerAudit                       []storage.RestrictionAudit
	Reports                          []healthView
	WelcomeAllowed                   bool
	Guilds                           []oauthGuild
	Modules                          []guildsettings.ToggleGroup
	Bulk                             *guildsettings.BulkPreview
	BulkToken                        string
	BulkTarget                       bool
	BulkEffects                      []string
	Filter                           guildsettings.ModuleFilter
	Number, Pages, Total, Prev, Next int
	Welcome                          storage.Welcome
	Channels                         []*discordgo.Channel
}

func render(w http.ResponseWriter, name string, p page) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := templates.ExecuteTemplate(w, name, p); err != nil {
		return
	}
}
