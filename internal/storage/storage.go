package storage

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
	"personal-discord-bot/internal/guildmodule"
)

type Store struct {
	db                 *sql.DB
	seeded             sync.Map
	policyMu           sync.Mutex
	ownerPolicy        atomic.Pointer[restrictionSnapshot]
	allowedGuilds      map[string]struct{}
	deniedGroups       map[string]map[string]struct{}
	configuredDefaults map[string]bool
	configured         bool
	legacyMulti        bool
	registeredDefaults map[string]bool
}
type restrictionSnapshot struct{ groups map[string]map[string]bool }
type Welcome struct{ Channel, Message string }

type GroupRestriction struct {
	Direct, Inherited bool
}

const (
	TicketArchiveChannelRestriction   = "ticket_archive_channel"
	TicketArchiveDMRestriction        = "ticket_archive_dm"
	TicketArchiveNoArchiveRestriction = "ticket_archive_no_archive"
)

type RestrictionAudit struct {
	Actor, ChangedAt, Guild, Group string
	WasRestricted, IsRestricted    bool
}

func (s *Store) GuildModuleRestrictionAudit(ctx context.Context, guild string, limit int) ([]RestrictionAudit, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT actor,changed_at,guild,module,was_restricted,is_restricted
		FROM guild_module_restriction_audit WHERE (? = '' OR guild=?) ORDER BY changed_at DESC,rowid DESC LIMIT ?`, guild, guild, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []RestrictionAudit
	for rows.Next() {
		var e RestrictionAudit
		var before, after int
		if err := rows.Scan(&e.Actor, &e.ChangedAt, &e.Guild, &e.Group, &before, &after); err != nil {
			return nil, err
		}
		e.WasRestricted, e.IsRestricted = before != 0, after != 0
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (s *Store) GuildModuleRestrictionAuditFor(ctx context.Context, guild, group string) (*RestrictionAudit, error) {
	var entry RestrictionAudit
	var before, after int
	err := s.db.QueryRowContext(ctx, `SELECT actor,changed_at,guild,module,was_restricted,is_restricted
		FROM guild_module_restriction_audit WHERE guild=? AND module=? ORDER BY changed_at DESC,id DESC LIMIT 1`, guild, group).
		Scan(&entry.Actor, &entry.ChangedAt, &entry.Guild, &entry.Group, &before, &after)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	entry.WasRestricted, entry.IsRestricted = before != 0, after != 0
	return &entry, nil
}

// GuildGroupRestrictions returns one policy snapshot for the owner's settings page.
func (s *Store) GuildGroupRestrictions(guild string) map[string]GroupRestriction {
	restrictions := make(map[string]GroupRestriction)
	if s.legacyPolicyActive() {
		for group := range s.deniedGroups[guild] {
			restrictions[group] = GroupRestriction{Direct: true}
		}
	} else if snapshot := s.ownerPolicy.Load(); snapshot != nil {
		for group := range snapshot.groups[guild] {
			restrictions[group] = GroupRestriction{Direct: true}
		}
	}
	for _, group := range []string{"member_logs", "message_logs", TicketArchiveChannelRestriction, TicketArchiveDMRestriction, TicketArchiveNoArchiveRestriction} {
		if restrictions[restrictionParent(group)].Direct {
			value := restrictions[group]
			value.Inherited = true
			restrictions[group] = value
		}
	}
	return restrictions
}

func Open(path string) (*Store, error) {
	return OpenBaseline(path, installedMigrations()...)
}

func (s *Store) Close() error { return s.db.Close() }

// ConfigureGuilds installs process-wide guild and group access rules. Call once before serving.
func (s *Store) ConfigureGuilds(allowed []string, denied map[string][]string, defaults map[string]bool) {
	s.configureGuilds(allowed, denied, defaults, false)
}

// RegisterModules adds per-store toggle groups and their initial states.
func (s *Store) RegisterModules(defaults map[string]bool) {
	if s == nil {
		return
	}
	if s.registeredDefaults == nil {
		s.registeredDefaults = make(map[string]bool)
	}
	for key, enabled := range defaults {
		if key != "" {
			s.registeredDefaults[key] = enabled
		}
	}
}

func (s *Store) ModuleGroups() map[string]bool {
	out := make(map[string]bool)
	for _, g := range guildmodule.Groups() {
		out[g.Key] = g.DefaultEnabled
	}
	if s != nil {
		for k, v := range s.registeredDefaults {
			out[k] = v
		}
	}
	return out
}

// ConfigureMultiGuilds restricts legacy settings to guilds with existing data.
func (s *Store) ConfigureMultiGuilds(allowed []string, denied map[string][]string, defaults map[string]bool) {
	s.configureGuilds(allowed, denied, defaults, true)
}

func (s *Store) configureGuilds(allowed []string, denied map[string][]string, defaults map[string]bool, legacyMulti bool) {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, guild := range allowed {
		allowedSet[guild] = struct{}{}
	}
	deniedSet := make(map[string]map[string]struct{}, len(denied))
	for guild, groups := range denied {
		set := make(map[string]struct{}, len(groups))
		for _, group := range groups {
			set[group] = struct{}{}
		}
		deniedSet[guild] = set
	}
	defaultSet := make(map[string]bool, len(defaults))
	for key, value := range defaults {
		defaultSet[key] = value
	}
	if s.configured {
		return
	}
	s.allowedGuilds, s.deniedGroups, s.configuredDefaults = allowedSet, deniedSet, defaultSet
	s.configured = true
	s.legacyMulti = legacyMulti
}

func (s *Store) GuildAllowed(guild string) bool {
	if s == nil || guild == "" {
		return false
	}
	if len(s.allowedGuilds) == 0 {
		return true
	}
	_, ok := s.allowedGuilds[guild]
	return ok
}

func (s *Store) GroupAllowed(guild, group string) bool {
	if !s.GuildAllowed(guild) {
		return false
	}
	if s.legacyPolicyActive() {
		return !s.legacyGroupDenied(guild, group)
	}
	snapshot := s.ownerPolicy.Load()
	if snapshot == nil {
		return true
	}
	active := snapshot.groups[guild]
	return !active[group] && !active[restrictionParent(group)]
}

func (s *Store) moduleDenied(ctx context.Context, q restrictionQueryer, guild, group string) (bool, error) {
	if s.legacyPolicyActive() {
		return s.legacyGroupDenied(guild, group), nil
	}
	return restrictionDenied(ctx, q, guild, group)
}

type restrictionQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func restrictionDenied(ctx context.Context, q restrictionQueryer, guild, group string) (bool, error) {
	keys := []string{group}
	if parent := restrictionParent(group); parent != "" {
		keys = append(keys, parent)
	}
	for _, key := range keys {
		var restricted int
		err := q.QueryRowContext(ctx, "SELECT restricted FROM guild_module_restrictions WHERE guild=? AND module=?", guild, key).Scan(&restricted)
		if err == nil && restricted != 0 {
			return true, nil
		}
		if err != nil && err != sql.ErrNoRows {
			return false, err
		}
	}
	return false, nil
}

func restrictionParent(group string) string {
	switch group {
	case "member_logs", "message_logs":
		return "logs"
	case "ticket_transcripts", "ticket_no_archive", TicketArchiveChannelRestriction, TicketArchiveDMRestriction, TicketArchiveNoArchiveRestriction:
		return "tickets"
	default:
		return ""
	}
}

func (s *Store) legacyPolicyActive() bool {
	for _, groups := range s.deniedGroups {
		if len(groups) != 0 {
			return true
		}
	}
	return false
}

func (s *Store) legacyGroupDenied(guild, group string) bool {
	groups := s.deniedGroups[guild]
	_, denied := groups[group]
	_, inherited := groups[restrictionParent(group)]
	if group == TicketArchiveChannelRestriction || group == TicketArchiveDMRestriction {
		_, legacyDenied := groups["ticket_transcripts"]
		denied = denied || legacyDenied
	}
	if group == TicketArchiveNoArchiveRestriction {
		_, legacyDenied := groups["ticket_no_archive"]
		denied = denied || legacyDenied
	}
	return denied || inherited
}

// GuildModuleRestrictions returns the configured owner policy by guild and group.
func (s *Store) GuildModuleRestrictions(ctx context.Context) (map[string]map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT guild,module,restricted FROM guild_module_restrictions WHERE restricted=1 ORDER BY guild,module")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]bool{}
	for rows.Next() {
		var guild, group string
		var restricted int
		if err := rows.Scan(&guild, &group, &restricted); err != nil {
			return nil, err
		}
		if out[guild] == nil {
			out[guild] = map[string]bool{}
		}
		out[guild][group] = restricted != 0
	}
	return out, rows.Err()
}

// SetGuildModuleRestriction atomically updates the active policy and records actual changes.
func (s *Store) SetGuildModuleRestriction(ctx context.Context, actor, guild, group string, restricted bool) error {
	if s == nil || s.db == nil {
		return errors.New("storage unavailable")
	}
	if actor == "" || guild == "" || group == "" {
		return errors.New("actor, guild and group are required")
	}
	s.policyMu.Lock()
	defer s.policyMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var prior int
	err = tx.QueryRowContext(ctx, "SELECT restricted FROM guild_module_restrictions WHERE guild=? AND module=?", guild, group).Scan(&prior)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == sql.ErrNoRows {
		prior = 0
	}
	next := 0
	if restricted {
		next = 1
	}
	if prior == next {
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO guild_module_restrictions(guild,module,restricted) VALUES(?,?,?)
		ON CONFLICT(guild,module) DO UPDATE SET restricted=excluded.restricted`, guild, group, next); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO guild_module_restriction_audit(actor,changed_at,guild,module,was_restricted,is_restricted)
		VALUES(?,?,?,?,?,?)`, actor, time.Now().UTC().Format(time.RFC3339Nano), guild, group, prior, next); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	current := s.ownerPolicy.Load()
	groups := cloneRestrictions(current)
	if groups[guild] == nil {
		groups[guild] = map[string]bool{}
	}
	if restricted {
		groups[guild][group] = true
	} else {
		delete(groups[guild], group)
	}
	s.ownerPolicy.Store(&restrictionSnapshot{groups: groups})
	return nil
}

func cloneRestrictions(current *restrictionSnapshot) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	if current == nil {
		return out
	}
	for guild, groups := range current.groups {
		out[guild] = make(map[string]bool, len(groups))
		for group, restricted := range groups {
			out[guild][group] = restricted
		}
	}
	return out
}

func (s *Store) insertConfiguredDefaults(ctx context.Context, guild string) error {
	if _, ok := s.seeded.Load(guild); ok {
		return nil
	}
	defaults := make(map[string]bool, len(s.configuredDefaults)+len(s.registeredDefaults))
	for k, v := range s.configuredDefaults {
		defaults[k] = v
	}
	for k, v := range s.registeredDefaults {
		if _, exists := defaults[k]; !exists {
			defaults[k] = v
		}
	}
	if len(defaults) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A legacy multi-guild ENV describes the existing installation. Never
	// opt a newly invited guild into data collection on that basis alone.
	var existing bool
	if s.legacyMulti {
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM guild_modules WHERE guild=? UNION ALL
			SELECT 1 FROM welcome WHERE guild=? UNION ALL
			SELECT 1 FROM log_channels WHERE guild=? UNION ALL
			SELECT 1 FROM ticket_config WHERE guild=? UNION ALL
			SELECT 1 FROM tickets WHERE guild=?)`, guild, guild, guild, guild, guild).Scan(&existing); err != nil {
			return err
		}
	} else {
		existing = true
	}
	for key, value := range defaults {
		v := 0
		if value && existing {
			v = 1
		}
		if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO guild_modules(guild,module,enabled) VALUES(?,?,?)", guild, key, v); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.seeded.Store(guild, true)
	return nil
}
func (s *Store) Welcome(ctx context.Context, guild string) (Welcome, error) {
	var w Welcome
	err := s.db.QueryRowContext(ctx, "SELECT channel,message FROM welcome WHERE guild=?", guild).Scan(&w.Channel, &w.Message)
	if err == sql.ErrNoRows {
		err = nil
	}
	return w, err
}
func (s *Store) SetWelcome(ctx context.Context, guild string, w Welcome) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO welcome VALUES(?,?,?) ON CONFLICT(guild) DO UPDATE SET channel=excluded.channel,message=excluded.message", guild, w.Channel, w.Message)
	return err
}

// CompareAndSetWelcome refuses to overwrite a setting changed since it was read.
func (s *Store) CompareAndSetWelcome(ctx context.Context, guild string, old, next Welcome) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var current Welcome
	err = tx.QueryRowContext(ctx, "SELECT channel,message FROM welcome WHERE guild=?", guild).Scan(&current.Channel, &current.Message)
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if current != old {
		return false, nil
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO welcome VALUES(?,?,?) ON CONFLICT(guild) DO UPDATE SET channel=excluded.channel,message=excluded.message", guild, next.Channel, next.Message)
	if err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
func (s *Store) Allow(ctx context.Context, guild, role string, allow bool) error {
	query := "DELETE FROM allowed_roles WHERE guild=? AND role=?"
	if allow {
		query = "INSERT OR IGNORE INTO allowed_roles VALUES(?,?)"
	}
	_, err := s.db.ExecContext(ctx, query, guild, role)
	return err
}
func (s *Store) Allowed(ctx context.Context, guild, role string) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM allowed_roles WHERE guild=? AND role=?", guild, role).Scan(&count)
	return count > 0, err
}

func (s *Store) LogChannel(ctx context.Context, guild, logType string) (string, error) {
	var ch string
	err := s.db.QueryRowContext(ctx, "SELECT channel FROM log_channels WHERE guild=? AND log_type=?", guild, logType).Scan(&ch)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return ch, err
}

// SetGeneralLogChannel keeps private ticket transcripts on their own destination.
func (s *Store) SetGeneralLogChannel(ctx context.Context, guild, channel string) error {
	return s.setLogChannels(ctx, guild, channel, "voice", "message", "member", "mod")
}

func (s *Store) SetLogChannel(ctx context.Context, guild, logType, channel string) error {
	if logType == "all" {
		return s.SetGeneralLogChannel(ctx, guild, channel)
	}
	return s.setLogChannels(ctx, guild, channel, logType)
}

func (s *Store) setLogChannels(ctx context.Context, guild, channel string, kinds ...string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, kind := range kinds {
		if _, err := tx.ExecContext(ctx, "INSERT INTO log_channels(guild,log_type,channel) VALUES(?,?,?) ON CONFLICT(guild,log_type) DO UPDATE SET channel=excluded.channel", guild, kind, channel); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteLogChannel(ctx context.Context, guild, logType string) error {
	if logType == "all" {
		_, err := s.db.ExecContext(ctx, "DELETE FROM log_channels WHERE guild=? AND log_type IN ('all','mod','member','message','voice')", guild)
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM log_channels WHERE guild=? AND log_type=?", guild, logType)
	return err
}

func (s *Store) AllLogChannels(ctx context.Context, guild string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT log_type, channel FROM log_channels WHERE guild=?", guild)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := make(map[string]string)
	for rows.Next() {
		var t, ch string
		if err := rows.Scan(&t, &ch); err != nil {
			return nil, err
		}
		m[t] = ch
	}
	return m, rows.Err()
}

type Warn struct {
	ID        string
	Guild     string
	User      string
	Moderator string
	Reason    string
	CreatedAt int64
}

func (s *Store) AddWarn(ctx context.Context, id, guild, user, mod, reason string, createdAt int64) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO warns(id, guild, user, moderator, reason, created_at) VALUES(?,?,?,?,?,?)", id, guild, user, mod, reason, createdAt)
	return err
}

func (s *Store) ListWarns(ctx context.Context, guild, user string, limit, offset int64) ([]Warn, int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,guild,user,moderator,reason,created_at,COUNT(*) OVER ()
		FROM warns WHERE guild=? AND user=? ORDER BY created_at DESC,id DESC LIMIT ? OFFSET ?`, guild, user, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var list []Warn
	var total int64
	for rows.Next() {
		var w Warn
		if err := rows.Scan(&w.ID, &w.Guild, &w.User, &w.Moderator, &w.Reason, &w.CreatedAt, &total); err != nil {
			return nil, 0, err
		}
		list = append(list, w)
	}
	return list, total, rows.Err()
}

func (s *Store) RemoveWarn(ctx context.Context, guild, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM warns WHERE guild=? AND id=?", guild, id)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	return affected > 0, err
}

type TicketConfig struct {
	Category            string
	SupportRole         string
	CategoryID          string
	SupportRoleID       string
	PanelChannelID      string
	TranscriptChannelID string
	LogChannelID        string
	ArchivePolicy       string
	SendOwnerCopy       bool
	TicketCounter       int
}

func (s *Store) GetTicketConfig(ctx context.Context, guild string) (TicketConfig, error) {
	var cfg TicketConfig
	err := s.db.QueryRowContext(ctx, "SELECT category, support_role, ticket_counter, panel_channel_id, transcript_channel_id, log_channel_id, archive_policy, send_owner_copy FROM ticket_config WHERE guild=?", guild).Scan(&cfg.Category, &cfg.SupportRole, &cfg.TicketCounter, &cfg.PanelChannelID, &cfg.TranscriptChannelID, &cfg.LogChannelID, &cfg.ArchivePolicy, &cfg.SendOwnerCopy)
	if err == sql.ErrNoRows {
		return TicketConfig{ArchivePolicy: "unconfigured"}, nil
	}
	if cfg.ArchivePolicy == "" {
		cfg.ArchivePolicy = "unconfigured"
	}
	cfg.CategoryID, cfg.SupportRoleID = cfg.Category, cfg.SupportRole
	return cfg, err
}

// SaveTicketConfig persists ticket setup and delivery policy without changing the counter.
func (s *Store) SaveTicketConfig(ctx context.Context, guild string, cfg TicketConfig) error {
	category, support := cfg.CategoryID, cfg.SupportRoleID
	if cfg.ArchivePolicy == "" {
		cfg.ArchivePolicy = "unconfigured"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO ticket_config(guild,category,support_role,ticket_counter,panel_channel_id,transcript_channel_id,log_channel_id,archive_policy,send_owner_copy)
VALUES(?,?,?, ?,?,?,?,?,?) ON CONFLICT(guild) DO UPDATE SET category=excluded.category,support_role=excluded.support_role,
 panel_channel_id=excluded.panel_channel_id,transcript_channel_id=excluded.transcript_channel_id,log_channel_id=excluded.log_channel_id,
 archive_policy=excluded.archive_policy,send_owner_copy=excluded.send_owner_copy`, guild, category, support, cfg.TicketCounter, cfg.PanelChannelID, cfg.TranscriptChannelID, cfg.LogChannelID, cfg.ArchivePolicy, cfg.SendOwnerCopy)
	return err
}

// UpdateTicketConfigField changes one whitelisted setting without overwriting concurrent policy edits.
func (s *Store) UpdateTicketConfigField(ctx context.Context, guild, field string, value any) error {
	if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO ticket_config(guild,category,support_role,ticket_counter,archive_policy) VALUES(?, '', '', 0, 'unconfigured')`, guild); err != nil {
		return err
	}
	columns := map[string]string{"category": "category", "support_role": "support_role", "panel_channel_id": "panel_channel_id", "transcript_channel_id": "transcript_channel_id", "log_channel_id": "log_channel_id", "send_owner_copy": "send_owner_copy"}
	column, ok := columns[field]
	if !ok {
		return errors.New("ticket config field is not writable")
	}
	_, err := s.db.ExecContext(ctx, "UPDATE ticket_config SET "+column+"=? WHERE guild=?", value, guild)
	return err
}

func (s *Store) SetTicketConfig(ctx context.Context, guild, category, supportRole string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO ticket_config(guild,category,support_role,ticket_counter,archive_policy) VALUES(?,?,?,0,'unconfigured')
ON CONFLICT(guild) DO UPDATE SET category=excluded.category,support_role=excluded.support_role`, guild, category, supportRole)
	return err
}

// UpdateTicketPanelConfig applies only options supplied when posting a panel.
func (s *Store) UpdateTicketPanelConfig(ctx context.Context, guild, category, supportRole string, panelChannel ...string) error {
	panel := ""
	if len(panelChannel) > 0 {
		panel = panelChannel[0]
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO ticket_config(guild,category,support_role,ticket_counter,panel_channel_id,archive_policy) VALUES(?,?,?,0,?,'unconfigured')
ON CONFLICT(guild) DO UPDATE SET category=COALESCE(NULLIF(excluded.category,''),ticket_config.category),
 support_role=COALESCE(NULLIF(excluded.support_role,''),ticket_config.support_role),
 panel_channel_id=COALESCE(NULLIF(excluded.panel_channel_id,''),ticket_config.panel_channel_id)`, guild, category, supportRole, panel)
	return err
}

func (s *Store) NextTicketNumber(ctx context.Context, guild string) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO ticket_config(guild, category, support_role, ticket_counter, archive_policy) VALUES(?, '', '', 0, 'unconfigured')", guild); err != nil {
		return 0, err
	}
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT ticket_counter FROM ticket_config WHERE guild=?", guild).Scan(&count); err != nil {
		return 0, err
	}
	count++
	if _, err := tx.ExecContext(ctx, "UPDATE ticket_config SET ticket_counter=? WHERE guild=?", count, guild); err != nil {
		return 0, err
	}
	return count, tx.Commit()
}

type TicketInfo struct {
	ChannelID string
	Guild     string
	OwnerID   string
	TicketNum int
	Status    string
	CreatedAt int64
}

func (s *Store) CreateTicket(ctx context.Context, channelID, guild, ownerID string, num int, createdAt int64) error {
	result, err := s.db.ExecContext(ctx, `INSERT INTO tickets(channel_id,guild,owner_id,ticket_num,status,created_at)
		SELECT ?,?,?,?,'open',? WHERE NOT EXISTS (SELECT 1 FROM tickets WHERE guild=? AND owner_id=? AND status='open')`, channelID, guild, ownerID, num, createdAt, guild, ownerID)
	if err != nil {
		return err
	}
	inserted, err := result.RowsAffected()
	if err == nil && inserted != 1 {
		return errors.New("owner already has an open ticket")
	}
	return err
}

func (s *Store) GetActiveTicket(ctx context.Context, guild, ownerID string) (string, error) {
	var chID string
	err := s.db.QueryRowContext(ctx, "SELECT channel_id FROM tickets WHERE guild=? AND owner_id=? AND status='open'", guild, ownerID).Scan(&chID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return chID, err
}

func (s *Store) CloseTicket(ctx context.Context, channelID string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE tickets SET status='closed' WHERE channel_id=?", channelID)
	return err
}

func (s *Store) GetTicket(ctx context.Context, channelID string) (*TicketInfo, error) {
	var t TicketInfo
	err := s.db.QueryRowContext(ctx, "SELECT channel_id, guild, owner_id, ticket_num, status, created_at FROM tickets WHERE channel_id=?", channelID).Scan(&t.ChannelID, &t.Guild, &t.OwnerID, &t.TicketNum, &t.Status, &t.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// ModuleEnabled reports whether a module is enabled. An absent setting uses
// the group's default; storage failures are returned to callers for fail-closed handling.
func (s *Store) ModuleEnabled(ctx context.Context, guild, module string) (bool, error) {
	if s == nil || s.db == nil {
		return false, errors.New("storage unavailable")
	}
	if guild == "" {
		return false, errors.New("guild is required")
	}
	if !s.GuildAllowed(guild) {
		return false, nil
	}
	restricted, err := s.moduleDenied(ctx, s.db, guild, module)
	if err != nil {
		return false, err
	}
	if restricted {
		return false, nil
	}
	if err := s.insertConfiguredDefaults(ctx, guild); err != nil {
		return false, err
	}
	var enabled int
	err = s.db.QueryRowContext(ctx, "SELECT enabled FROM guild_modules WHERE guild=? AND module=?", guild, module).Scan(&enabled)
	if err == sql.ErrNoRows {
		if module == "ticket_no_archive" || module == "ticket_transcripts" || module == "member_logs" || module == "message_logs" {
			return false, nil
		}
		group, ok := guildmodule.Lookup(module)
		return !ok || group.DefaultEnabled, nil
	}
	if err != nil {
		return false, err
	}
	return enabled == 1, nil
}

// IsModuleEnabled preserves the legacy API and fails closed on storage errors.
func (s *Store) IsModuleEnabled(ctx context.Context, guild, module string) bool {
	enabled, err := s.ModuleEnabled(ctx, guild, module)
	return err == nil && enabled
}

// ArchivePolicyAllowed checks the selected per-guild close mode against current owner policy.
func (s *Store) ArchivePolicyAllowed(ctx context.Context, guild, policy string) (bool, error) {
	if policy != "channel" && policy != "dm" && policy != "no_archive" {
		return false, errors.New("invalid ticket archive policy")
	}
	key := map[string]string{"channel": TicketArchiveChannelRestriction, "dm": TicketArchiveDMRestriction, "no_archive": TicketArchiveNoArchiveRestriction}[policy]
	if !s.GuildAllowed(guild) {
		return false, nil
	}
	for _, group := range []string{"tickets", key} {
		denied, err := s.moduleDenied(ctx, s.db, guild, group)
		if err != nil || denied {
			return false, err
		}
	}
	return true, nil
}

// SetTicketArchivePolicy validates and saves one explicit close mode atomically.
func (s *Store) SetTicketArchivePolicy(ctx context.Context, guild, policy string) error {
	if s == nil || s.db == nil || guild == "" {
		return errors.New("storage unavailable or guild is required")
	}
	if policy != "channel" && policy != "dm" && policy != "no_archive" {
		return errors.New("invalid ticket archive policy")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	key := map[string]string{"channel": TicketArchiveChannelRestriction, "dm": TicketArchiveDMRestriction, "no_archive": TicketArchiveNoArchiveRestriction}[policy]
	denied := !s.GuildAllowed(guild)
	for _, group := range []string{"tickets", key} {
		blocked, checkErr := s.moduleDenied(ctx, tx, guild, group)
		if checkErr != nil {
			return checkErr
		}
		denied = denied || blocked
	}
	if denied {
		return errors.New("ticket policy restricted by owner")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ticket_config(guild,category,support_role,ticket_counter,archive_policy)
	VALUES(?, '', '', 0, ?) ON CONFLICT(guild) DO UPDATE SET archive_policy=excluded.archive_policy`, guild, policy); err != nil {
		return err
	}
	return tx.Commit()
}

// SetTicketPolicy keeps the former two-choice call sites source compatible.
func (s *Store) SetTicketPolicy(ctx context.Context, guild string, archive bool) error {
	if archive {
		return s.SetTicketArchivePolicy(ctx, guild, "channel")
	}
	return s.SetTicketArchivePolicy(ctx, guild, "no_archive")
}

// SetModuleEnabled updates the toggle status of a module for a guild.
func (s *Store) SetModuleEnabled(ctx context.Context, guild, module string, enabled bool) error {
	if s == nil || s.db == nil {
		return errors.New("storage unavailable")
	}
	if guild == "" {
		return errors.New("guild is required")
	}
	if !s.GuildAllowed(guild) {
		return nil
	}
	val := 0
	if enabled {
		val = 1
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	restricted, err := s.moduleDenied(ctx, tx, guild, module)
	if err != nil {
		return err
	}
	if restricted {
		return errors.New("module restricted by bot owner")
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO guild_modules(guild, module, enabled) VALUES(?,?,?) ON CONFLICT(guild, module) DO UPDATE SET enabled=excluded.enabled", guild, module, val); err != nil {
		return err
	}
	return tx.Commit()
}

// ToggleModuleEnabled atomically reads and flips a module's effective setting.
func (s *Store) ToggleModuleEnabled(ctx context.Context, guild, module string) (bool, error) {
	if s == nil || s.db == nil {
		return false, errors.New("storage unavailable")
	}
	if guild == "" {
		return false, errors.New("guild is required")
	}
	if !s.GuildAllowed(guild) {
		return false, nil
	}
	if err := s.insertConfiguredDefaults(ctx, guild); err != nil {
		return false, err
	}
	initial := 0
	group, ok := guildmodule.Lookup(module)
	if !ok || !group.DefaultEnabled {
		initial = 1
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	restricted, err := s.moduleDenied(ctx, tx, guild, module)
	if err != nil {
		return false, err
	}
	if restricted {
		return false, errors.New("module restricted by bot owner")
	}
	var enabled int
	err = tx.QueryRowContext(ctx, `INSERT INTO guild_modules(guild,module,enabled) VALUES(?,?,?)
		ON CONFLICT(guild,module) DO UPDATE SET enabled=1-guild_modules.enabled
		RETURNING enabled`, guild, module, initial).Scan(&enabled)
	if err != nil {
		return false, err
	}
	return enabled == 1, tx.Commit()
}

// SetGuildModulesEnabled changes every toggleable group in one transaction.
func (s *Store) SetGuildModulesEnabled(ctx context.Context, guild string, enabled bool) error {
	if s == nil || s.db == nil {
		return errors.New("storage unavailable")
	}
	if guild == "" {
		return errors.New("guild is required")
	}
	if !s.GuildAllowed(guild) {
		return nil
	}
	if err := s.insertConfiguredDefaults(ctx, guild); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	value := 0
	if enabled {
		value = 1
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO guild_modules(guild,module,enabled) VALUES(?,?,?) ON CONFLICT(guild,module) DO UPDATE SET enabled=excluded.enabled")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for group := range s.ModuleGroups() {
		denied, checkErr := s.moduleDenied(ctx, tx, guild, group)
		if checkErr != nil {
			return checkErr
		}
		if denied {
			continue
		}
		if _, err = stmt.ExecContext(ctx, guild, group, value); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetGuildModules returns the enabled/disabled status of all toggleable modules for a guild.
func (s *Store) GetGuildModules(ctx context.Context, guild string) (map[string]bool, error) {
	res := make(map[string]bool)
	for key, enabled := range s.ModuleGroups() {
		res[key] = enabled
	}
	if s == nil || s.db == nil || guild == "" {
		return res, errors.New("storage unavailable or guild is required")
	}
	if !s.GuildAllowed(guild) {
		for key := range res {
			res[key] = false
		}
		return res, nil
	}
	if err := s.insertConfiguredDefaults(ctx, guild); err != nil {
		return res, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT module, enabled FROM guild_modules WHERE guild=?", guild)
	if err != nil {
		return res, err
	}
	defer rows.Close()
	for rows.Next() {
		var mod string
		var en int
		if err := rows.Scan(&mod, &en); err != nil {
			return nil, err
		}
		res[mod] = (en == 1)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for key := range res {
		if !s.GroupAllowed(guild, key) {
			res[key] = false
		}
	}
	return res, nil
}
