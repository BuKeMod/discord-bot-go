package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"personal-discord-bot/internal/guildmodule"
)

// ErrStaleModuleVersion means a required transition was based on an older view.
var ErrStaleModuleVersion = errors.New("guild module setting changed; refresh and try again")

// GetGuildModuleVersion returns the configured switch and its transition version.
// An absent version row is version zero.
func (s *Store) GetGuildModuleVersion(ctx context.Context, guild, module string) (bool, int64, error) {
	if s == nil || s.db == nil || guild == "" || module == "" {
		return false, 0, errors.New("storage unavailable or guild and module are required")
	}
	if !s.GuildAllowed(guild) {
		return false, 0, nil
	}
	return s.readModuleSetting(ctx, s.db, guild, module)
}

func (s *Store) readModuleSetting(ctx context.Context, q restrictionQueryer, guild, module string) (bool, int64, error) {
	initial, ok := s.configuredDefaults[module]
	if !ok {
		initial, ok = s.registeredDefaults[module]
	}
	if !ok {
		group, _ := guildmodule.Lookup(module)
		initial = group.DefaultEnabled
	}
	var enabled bool
	var version int64
	err := q.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT enabled FROM guild_modules WHERE guild=? AND module=?), ?),
		COALESCE((SELECT version FROM guild_module_versions WHERE guild=? AND module=?), 0)`,
		guild, module, initial, guild, module).Scan(&enabled, &version)
	return enabled, version, err
}

func writeModuleSetting(ctx context.Context, tx *sql.Tx, guild, module string, enabled, changed bool) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO guild_modules(guild,module,enabled) VALUES(?,?,?)
		ON CONFLICT(guild,module) DO UPDATE SET enabled=excluded.enabled`, guild, module, enabled); err != nil {
		return err
	}
	if !changed {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO guild_module_versions(guild,module,version) VALUES(?,?,1)
		ON CONFLICT(guild,module) DO UPDATE SET version=guild_module_versions.version+1`, guild, module)
	return err
}

// SetModuleEnabledAtVersion applies a transition only if the caller's view is
// current. A request already at its target succeeds without checking the view.
func (s *Store) SetModuleEnabledAtVersion(ctx context.Context, guild, module string, enabled bool, expectedVersion int64) (bool, int64, error) {
	if s == nil || s.db == nil {
		return false, 0, errors.New("storage unavailable")
	}
	if guild == "" || module == "" {
		return false, 0, errors.New("guild and module are required")
	}
	if !s.GuildAllowed(guild) {
		return false, 0, errors.New("guild not allowed")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, 0, err
	}
	defer tx.Rollback()
	denied, err := s.moduleDenied(ctx, tx, guild, module)
	if err != nil {
		return false, 0, err
	}
	if denied {
		return false, 0, errors.New("module restricted by bot owner")
	}
	current, version, err := s.readModuleSetting(ctx, tx, guild, module)
	if err != nil {
		return false, 0, err
	}
	if current == enabled {
		return false, version, tx.Commit()
	}
	if version != expectedVersion {
		return false, version, ErrStaleModuleVersion
	}
	if err := writeModuleSetting(ctx, tx, guild, module, enabled, true); err != nil {
		return false, 0, err
	}
	if err := tx.Commit(); err != nil {
		return false, 0, fmt.Errorf("commit module setting transition: %w", err)
	}
	return true, version + 1, nil
}
