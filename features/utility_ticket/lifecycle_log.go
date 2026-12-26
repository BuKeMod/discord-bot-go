package utility_ticket

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/bwmarrin/discordgo"
)

// lifecycleLog sends metadata only to the configured lifecycle log channel.
// Delivery failures are non-fatal because logging must not block ticket work.
func (h *handler) lifecycleLog(ctx context.Context, s *discordgo.Session, guild, event string) {
	cfg, err := h.Store.GetTicketConfig(ctx, guild)
	if err != nil || cfg.LogChannelID == "" {
		return
	}
	ch, err := s.Channel(cfg.LogChannelID, discordgo.WithContext(ctx))
	if err != nil || !ticketTextChannel(ch, cfg.LogChannelID, guild) {
		slog.Warn("ticket lifecycle log destination unavailable", "guild", guild)
		return
	}
	if _, err := s.ChannelMessageSendComplex(cfg.LogChannelID, &discordgo.MessageSend{
		Content: fmt.Sprintf("%s", event), AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	}, discordgo.WithContext(ctx)); err != nil {
		slog.Warn("ticket lifecycle log delivery failed", "guild", guild)
	}
}
