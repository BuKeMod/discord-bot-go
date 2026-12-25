package logs_message

import (
	"context"

	"github.com/bwmarrin/discordgo"
)

func (m *module) isNonTicket(ctx context.Context, sourceID string) bool {
	ticket, err := m.Store.GetTicket(ctx, sourceID)
	return err == nil && ticket == nil
}

func publicSourceInState(s *discordgo.Session, guildID, sourceID string) bool {
	if s == nil || s.State == nil {
		return false
	}
	ch, err := s.State.Channel(sourceID)
	if err != nil {
		return false
	}
	guild, err := s.State.Guild(guildID)
	if err != nil {
		return false
	}
	s.State.RLock()
	defer s.State.RUnlock()
	return ch.ID == sourceID && publicMessageSource(ch, guildID, guild.Roles)
}

func (m *module) canSendMessageLog(ctx context.Context, s *discordgo.Session, guildID, sourceID, logID string) bool {
	if guildID == "" || sourceID == "" || !m.isNonTicket(ctx, sourceID) {
		return false
	}
	log, err := s.Channel(logID, discordgo.WithContext(ctx))
	if err != nil || log == nil || log.ID != logID || log.GuildID != guildID || !isMessageLogTextChannel(log) {
		return false
	}
	roles, err := s.GuildRoles(guildID, discordgo.WithContext(ctx))
	if err != nil {
		return false
	}
	source, err := s.Channel(sourceID, discordgo.WithContext(ctx))
	return err == nil && source != nil && source.ID == sourceID && publicMessageSource(source, guildID, roles)
}

// Only mirror channels every guild member can read. Thread audiences depend on
// their parent and thread membership, which this check does not establish.
func publicMessageSource(ch *discordgo.Channel, guildID string, roles []*discordgo.Role) bool {
	if ch.GuildID != guildID || !isMessageLogTextChannel(ch) || ch.NSFW || ch.PermissionOverwrites == nil {
		return false
	}
	const required = discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory
	var permissions int64
	foundEveryone := false
	for _, role := range roles {
		if role != nil && role.ID == guildID {
			permissions, foundEveryone = role.Permissions, true
			break
		}
	}
	for _, overwrite := range ch.PermissionOverwrites {
		if overwrite == nil {
			return false
		}
		if overwrite.ID == guildID && overwrite.Type == discordgo.PermissionOverwriteTypeRole {
			permissions = (permissions &^ overwrite.Deny) | overwrite.Allow
		} else if overwrite.Deny&required != 0 {
			return false
		}
	}
	return foundEveryone && permissions&required == required
}

func isMessageLogTextChannel(ch *discordgo.Channel) bool {
	return ch.Type == discordgo.ChannelTypeGuildText || ch.Type == discordgo.ChannelTypeGuildNews
}
