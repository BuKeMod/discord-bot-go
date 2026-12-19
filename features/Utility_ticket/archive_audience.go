package utility_ticket

import (
	"context"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/storage"
)

func (h *handler) archiveChannelAllowed(ctx context.Context, s *discordgo.Session, ticket *storage.TicketInfo, target string) bool {
	if target == "" || target == ticket.ChannelID {
		return false
	}
	configured, err := h.Store.LogChannel(ctx, ticket.Guild, "ticket")
	if err != nil || configured != target {
		return false
	}
	otherTicket, err := h.Store.GetTicket(ctx, target)
	if err != nil || otherTicket != nil {
		return false
	}
	settings, err := h.Store.GetTicketConfig(ctx, ticket.Guild)
	if err != nil {
		return false
	}
	source := archiveSource(ctx, s, ticket)
	if source == nil {
		return false
	}
	log, err := s.Channel(target, discordgo.WithContext(ctx))
	if err != nil || !ticketTextChannel(log, target, ticket.Guild) {
		return false
	}

	// The guild owner and administrators already have access to both rooms.
	// For everyone else, prove the destination only grants access to the same
	// ticket owner, this bot, or the support role with access to the ticket.
	const view = discordgo.PermissionViewChannel
	restricted := false
	for _, overwrite := range log.PermissionOverwrites {
		if overwrite == nil {
			return false
		}
		if overwrite.Type == discordgo.PermissionOverwriteTypeRole && overwrite.ID == ticket.Guild {
			if overwrite.Allow&view != 0 || overwrite.Deny&view == 0 {
				return false
			}
			restricted = true
			continue
		}
		if overwrite.Allow&view == 0 {
			continue
		}
		switch overwrite.Type {
		case discordgo.PermissionOverwriteTypeMember:
			if overwrite.ID != h.BotID && (overwrite.ID != ticket.OwnerID || !readsTicket(source, overwrite.Type, overwrite.ID)) {
				return false
			}
		case discordgo.PermissionOverwriteTypeRole:
			if overwrite.ID != settings.SupportRole || !readsTicket(source, overwrite.Type, overwrite.ID) {
				return false
			}
		default:
			return false
		}
	}
	return restricted
}

func archiveSource(ctx context.Context, s *discordgo.Session, t *storage.TicketInfo) *discordgo.Channel {
	source, err := s.Channel(t.ChannelID, discordgo.WithContext(ctx))
	if err != nil || !ticketTextChannel(source, t.ChannelID, t.Guild) || source.NSFW {
		return nil
	}
	return source
}

func readsTicket(source *discordgo.Channel, kind discordgo.PermissionOverwriteType, id string) bool {
	const read = discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory
	allowed := false
	for _, overwrite := range source.PermissionOverwrites {
		if overwrite == nil {
			return false
		}
		if overwrite.Type == kind && overwrite.ID == id {
			allowed = overwrite.Allow&read == read && overwrite.Deny&read == 0
		} else if kind == discordgo.PermissionOverwriteTypeRole && overwrite.Type == discordgo.PermissionOverwriteTypeMember && overwrite.Deny&read != 0 {
			// A member-specific deny takes precedence over their support role.
			return false
		}
	}
	return allowed
}

func ticketTextChannel(ch *discordgo.Channel, id, guild string) bool {
	return ch != nil && ch.ID == id && ch.GuildID == guild && ch.Type == discordgo.ChannelTypeGuildText
}
