package utility_ticket

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/features/logs_config"
)

type adminLogEvent uint8

const (
	adminLogRecoveryNeedsReview adminLogEvent = iota + 1
	adminLogRecoveryStarted
	adminLogRecoveryCompleted
)

func (e adminLogEvent) text() string {
	switch e {
	case adminLogRecoveryNeedsReview:
		return "needs administrator review"
	case adminLogRecoveryStarted:
		return "recovery started"
	case adminLogRecoveryCompleted:
		return "recovery completed"
	default:
		return ""
	}
}

// adminLog records a generic incident in the system log and sends a minimal
// notice only after rechecking the configured channel's current audience.
func (h *handler) adminLog(ctx context.Context, s *discordgo.Session, guild, ticketChannel string, event adminLogEvent) {
	status := event.text()
	if h.Store == nil || guild == "" || status == "" {
		slog.Warn("ticket Admin Log incident", "guild", guild, "operation", "unavailable")
		return
	}
	ticket, err := h.Store.GetTicket(ctx, ticketChannel)
	if err != nil || ticket == nil || ticket.Guild != guild {
		slog.Warn("ticket Admin Log incident", "guild", guild, "operation", status)
		return
	}
	slog.Warn("ticket Admin Log incident", "guild", guild, "ticket_number", ticket.TicketNum, "operation", status)
	cfg, err := h.Store.GetAdminLogConfig(ctx, guild)
	if err != nil || cfg.ChannelID == "" {
		return
	}
	if _, err := logs_config.VerifyAdminLogDestination(ctx, s, guild, h.BotID, cfg); err != nil {
		slog.Warn("ticket Admin Log delivery skipped", "guild", guild, "ticket_number", ticket.TicketNum, "operation", "audience_unverified")
		return
	}
	content := fmt.Sprintf("Ticket #%d: %s.", ticket.TicketNum, status)
	if _, err := s.ChannelMessageSendComplex(cfg.ChannelID, &discordgo.MessageSend{
		Content:         content,
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	}, discordgo.WithContext(ctx)); err != nil {
		slog.Warn("ticket Admin Log delivery failed", "guild", guild, "ticket_number", ticket.TicketNum, "operation", "send")
	}
}
