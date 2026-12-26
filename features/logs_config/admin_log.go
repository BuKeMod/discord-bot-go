package logs_config

import (
	"context"
	"errors"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/storage"
)

// VerifyAdminLogDestination rechecks the complete audience and bot send access.
// Unknown overwrite shapes fail closed because they may grant access to others.
func VerifyAdminLogDestination(ctx context.Context, s *discordgo.Session, guild, botID string, cfg storage.AdminLogConfig) (*discordgo.Channel, error) {
	if s == nil || guild == "" || cfg.ChannelID == "" || botID == "" {
		return nil, errors.New("Admin Log destination is incomplete")
	}
	ch, err := s.Channel(cfg.ChannelID, discordgo.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	if ch == nil || ch.ID != cfg.ChannelID || ch.GuildID != guild || ch.Type != discordgo.ChannelTypeGuildText {
		return nil, errors.New("Admin Log channel unavailable")
	}
	everyoneDenied := false
	staffAllowed := cfg.StaffRoleID == ""
	for _, overwrite := range ch.PermissionOverwrites {
		if overwrite == nil {
			return nil, errors.New("empty permission overwrite")
		}
		viewAllowed := overwrite.Allow&discordgo.PermissionViewChannel != 0
		viewDenied := overwrite.Deny&discordgo.PermissionViewChannel != 0
		switch overwrite.Type {
		case discordgo.PermissionOverwriteTypeRole:
			if overwrite.ID == guild {
				everyoneDenied = viewDenied && !viewAllowed
				continue
			}
			if cfg.StaffRoleID != "" && overwrite.ID == cfg.StaffRoleID {
				staffAllowed = viewAllowed && !viewDenied
				continue
			}
			return nil, errors.New("unexpected Admin Log role audience")
		case discordgo.PermissionOverwriteTypeMember:
			if overwrite.ID != botID {
				return nil, errors.New("unexpected Admin Log member audience")
			}
		default:
			return nil, errors.New("unknown Admin Log audience")
		}
	}
	if !everyoneDenied || !staffAllowed {
		return nil, errors.New("Admin Log audience is not private")
	}
	if cfg.StaffRoleID != "" {
		roles, err := s.GuildRoles(guild, discordgo.WithContext(ctx))
		if err != nil {
			return nil, err
		}
		found := false
		everyoneIsAdmin := false
		for _, role := range roles {
			if role == nil {
				continue
			}
			if role.ID == guild && role.Permissions&discordgo.PermissionAdministrator != 0 {
				everyoneIsAdmin = true
			}
			if role.ID == cfg.StaffRoleID {
				found = role.Permissions&discordgo.PermissionAdministrator == 0
			}
		}
		if everyoneIsAdmin {
			return nil, errors.New("Admin Log @everyone has Administrator")
		}
		if !found {
			return nil, errors.New("Admin Log staff role unavailable")
		}
	} else {
		roles, err := s.GuildRoles(guild, discordgo.WithContext(ctx))
		if err != nil {
			return nil, err
		}
		for _, role := range roles {
			if role != nil && role.ID == guild && role.Permissions&discordgo.PermissionAdministrator != 0 {
				return nil, errors.New("Admin Log @everyone role is administrator")
			}
		}
	}
	allowed, err := featureutil.BotHasChannelPermissions(ctx, s, guild, botID, ch, discordgo.PermissionViewChannel|discordgo.PermissionSendMessages)
	if err != nil || !allowed {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("bot cannot send to Admin Log")
	}
	return ch, nil
}
