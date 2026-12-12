package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
	"personal-discord-bot/internal/guildmodule"
)

type Store struct{ db *sql.DB }
type Welcome struct{ Channel, Message string }

func Open(path string) (*Store, error) {
	info, statErr := os.Stat(path)
	existingDatabase := statErr == nil && info.Size() > 0
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return nil, statErr
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout=5000;
 PRAGMA journal_mode=WAL;
`)
	if err == nil {
		var version int
		err = db.QueryRow("PRAGMA user_version").Scan(&version)
		if err == nil && existingDatabase && version < len(migrations) {
			err = SnapshotBeforeMigration(path)
		}
	}
	if err == nil {
		err = migrate(db)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}
func (s *Store) Close() error { return s.db.Close() }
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

// TicketLogTarget is shared by the setup panel and transcript delivery.
// An empty result means delivery to the ticket owner's DM.
func TicketLogTarget(logs map[string]string) string {
	for _, kind := range []string{"ticket", "mod", "all"} {
		if id := logs[kind]; id != "" {
			return id
		}
	}
	return ""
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
		return s.setLogChannels(ctx, guild, channel, "voice", "message", "member", "mod", "ticket")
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
		_, err := s.db.ExecContext(ctx, "DELETE FROM log_channels WHERE guild=?", guild)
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

func (s *Store) ListWarns(ctx context.Context, guild, user string) ([]Warn, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, guild, user, moderator, reason, created_at FROM warns WHERE guild=? AND user=? ORDER BY created_at DESC", guild, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Warn
	for rows.Next() {
		var w Warn
		if err := rows.Scan(&w.ID, &w.Guild, &w.User, &w.Moderator, &w.Reason, &w.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, w)
	}
	return list, rows.Err()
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
	Category      string
	SupportRole   string
	TicketCounter int
}

func (s *Store) GetTicketConfig(ctx context.Context, guild string) (TicketConfig, error) {
	var cfg TicketConfig
	err := s.db.QueryRowContext(ctx, "SELECT category, support_role, ticket_counter FROM ticket_config WHERE guild=?", guild).Scan(&cfg.Category, &cfg.SupportRole, &cfg.TicketCounter)
	if err == sql.ErrNoRows {
		return TicketConfig{}, nil
	}
	return cfg, err
}

func (s *Store) SetTicketConfig(ctx context.Context, guild, category, supportRole string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO ticket_config(guild, category, support_role, ticket_counter)
VALUES(?,?,?, 0)
ON CONFLICT(guild) DO UPDATE SET category=excluded.category, support_role=excluded.support_role;`, guild, category, supportRole)
	return err
}

func (s *Store) NextTicketNumber(ctx context.Context, guild string) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO ticket_config(guild, category, support_role, ticket_counter) VALUES(?, '', '', 0)", guild); err != nil {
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
	_, err := s.db.ExecContext(ctx, "INSERT INTO tickets(channel_id, guild, owner_id, ticket_num, status, created_at) VALUES(?,?,?,?, 'open', ?)", channelID, guild, ownerID, num, createdAt)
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
	var enabled int
	err := s.db.QueryRowContext(ctx, "SELECT enabled FROM guild_modules WHERE guild=? AND module=?", guild, module).Scan(&enabled)
	if err == sql.ErrNoRows {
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

// SetModuleEnabled updates the toggle status of a module for a guild.
func (s *Store) SetModuleEnabled(ctx context.Context, guild, module string, enabled bool) error {
	if s == nil || s.db == nil {
		return errors.New("storage unavailable")
	}
	if guild == "" {
		return errors.New("guild is required")
	}
	val := 0
	if enabled {
		val = 1
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO guild_modules(guild, module, enabled) VALUES(?,?,?) ON CONFLICT(guild, module) DO UPDATE SET enabled=excluded.enabled", guild, module, val)
	return err
}

// ToggleModuleEnabled atomically reads and flips a module's effective setting.
func (s *Store) ToggleModuleEnabled(ctx context.Context, guild, module string) (bool, error) {
	if s == nil || s.db == nil {
		return false, errors.New("storage unavailable")
	}
	if guild == "" {
		return false, errors.New("guild is required")
	}
	initial := 0
	group, ok := guildmodule.Lookup(module)
	if !ok || !group.DefaultEnabled {
		initial = 1
	}
	var enabled int
	err := s.db.QueryRowContext(ctx, `INSERT INTO guild_modules(guild,module,enabled) VALUES(?,?,?)
		ON CONFLICT(guild,module) DO UPDATE SET enabled=1-guild_modules.enabled
		RETURNING enabled`, guild, module, initial).Scan(&enabled)
	return enabled == 1, err
}

// SetGuildModulesEnabled changes every toggleable group in one transaction.
func (s *Store) SetGuildModulesEnabled(ctx context.Context, guild string, enabled bool) error {
	if s == nil || s.db == nil {
		return errors.New("storage unavailable")
	}
	if guild == "" {
		return errors.New("guild is required")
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
	for _, group := range guildmodule.Groups() {
		if _, err = stmt.ExecContext(ctx, guild, group.Key, value); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetGuildModules returns the enabled/disabled status of all toggleable modules for a guild.
func (s *Store) GetGuildModules(ctx context.Context, guild string) (map[string]bool, error) {
	res := make(map[string]bool)
	for _, group := range guildmodule.Groups() {
		res[group.Key] = group.DefaultEnabled
	}
	if s == nil || s.db == nil || guild == "" {
		return res, errors.New("storage unavailable or guild is required")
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
	return res, rows.Err()
}
