package utility_ticket

import (
	"context"
	"errors"
	"slices"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/storage"
)

func (h *handler) ticketSupport(ctx context.Context, t *storage.TicketInfo, ch *discordgo.Channel, user string, memberRoles []string) (bool, error) {
	cfg, err := h.Store.GetTicketConfig(ctx, t.Guild)
	if err != nil {
		return false, err
	}
	role := cfg.SupportRole
	if role == "" || role == t.Guild || !slices.Contains(memberRoles, role) || !ticketTextChannel(ch, t.ChannelID, t.Guild) {
		return false, nil
	}
	const view = discordgo.PermissionViewChannel
	hasTicketGrant := false
	for _, ow := range ch.PermissionOverwrites {
		if ow == nil {
			return false, nil
		}
		if ow.Type == discordgo.PermissionOverwriteTypeMember && ow.ID == user && ow.Deny&view != 0 {
			return false, nil
		}
		if ow.Type == discordgo.PermissionOverwriteTypeRole && ow.ID == role && ow.Allow&view != 0 {
			hasTicketGrant = true
		}
	}
	return hasTicketGrant, nil
}

// A queued interaction no longer represents current membership or privileges.
func (h *handler) liveTicketCloser(ctx context.Context, s *discordgo.Session, t *storage.TicketInfo, actor string, adminOnly bool) bool {
	if !h.Store.IsModuleEnabled(ctx, t.Guild, "tickets") {
		return false
	}
	// Use a value target to handle a malformed empty member response safely.
	endpoint := discordgo.EndpointGuildMember(t.Guild, actor)
	body, err := s.RequestWithBucketID("GET", endpoint, nil, discordgo.EndpointGuildMember(t.Guild, ""), discordgo.WithContext(ctx))
	if err != nil {
		return false
	}
	var member discordgo.Member
	if err := discordgo.Unmarshal(body, &member); err != nil || member.User == nil || member.User.ID != actor || member.Roles == nil {
		return false
	}
	if !adminOnly && actor == t.OwnerID {
		return true
	}
	roles, err := s.GuildRoles(t.Guild, discordgo.WithContext(ctx))
	if err != nil {
		return false
	}
	if featureutil.ChannelPermissions(t.Guild, actor, member.Roles, roles, nil)&discordgo.PermissionAdministrator != 0 {
		return true
	}
	if !adminOnly {
		ch, err := s.Channel(t.ChannelID, discordgo.WithContext(ctx))
		if err != nil {
			return false
		}
		support, err := h.ticketSupport(ctx, t, ch, actor, member.Roles)
		if err != nil {
			return false
		}
		if support {
			return featureutil.ChannelPermissions(t.Guild, actor, member.Roles, roles, ch)&discordgo.PermissionViewChannel != 0
		}
	}
	guild, err := s.Guild(t.Guild, discordgo.WithContext(ctx))
	return err == nil && guild != nil && guild.ID == t.Guild && guild.OwnerID == actor
}

var errTicketCloserRevoked = errors.New("ticket closure authorization changed")
