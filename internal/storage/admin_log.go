package storage

import (
	"context"
	"database/sql"
	"errors"
)

// AdminLogConfig stores the shared private alert destination for one guild.
type AdminLogConfig struct {
	ChannelID   string
	StaffRoleID string
}

func (s *Store) GetAdminLogConfig(ctx context.Context, guild string) (AdminLogConfig, error) {
	var cfg AdminLogConfig
	err := s.db.QueryRowContext(ctx, `SELECT channel, staff_role FROM admin_log_config WHERE guild=?`, guild).Scan(&cfg.ChannelID, &cfg.StaffRoleID)
	if errors.Is(err, sql.ErrNoRows) {
		return AdminLogConfig{}, nil
	}
	return cfg, err
}

func (s *Store) SetAdminLogConfig(ctx context.Context, guild string, cfg AdminLogConfig) error {
	if guild == "" || cfg.ChannelID == "" {
		return errors.New("guild and Admin Log channel are required")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO admin_log_config(guild, channel, staff_role) VALUES(?,?,?)
ON CONFLICT(guild) DO UPDATE SET channel=excluded.channel, staff_role=excluded.staff_role`, guild, cfg.ChannelID, cfg.StaffRoleID)
	return err
}

func (s *Store) DeleteAdminLogConfig(ctx context.Context, guild string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM admin_log_config WHERE guild=?`, guild)
	return err
}
