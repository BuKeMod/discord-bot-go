package utility_ticket

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/features/logs_config"
	"personal-discord-bot/internal/storage"
)

type adminLogEvent uint8

const (
	adminLogRecoveryNeedsReview adminLogEvent = iota + 1
	adminLogRecoveryStarted
	adminLogRecoveryCompleted
)

const maxAdminLogAttempts = 5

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

func (e adminLogEvent) status() string {
	switch e {
	case adminLogRecoveryNeedsReview:
		return "review"
	case adminLogRecoveryStarted:
		return "recovering"
	case adminLogRecoveryCompleted:
		return "resolved"
	default:
		return ""
	}
}

// adminLog records one durable incident and updates its existing minimal notice.
func (h *handler) adminLog(ctx context.Context, s *discordgo.Session, guild, ticketChannel string, event adminLogEvent) {
	if h.Store == nil || guild == "" || event.status() == "" {
		return
	}
	ticket, err := h.Store.GetTicket(ctx, ticketChannel)
	if err != nil || ticket == nil || ticket.Guild != guild {
		slog.Warn("ticket Admin Log incident", "guild", guild, "operation", "ticket_unavailable")
		return
	}
	incident, err := h.Store.TicketRecoveryIncident(ctx, ticketChannel)
	if err != nil {
		slog.Warn("ticket Admin Log incident", "guild", guild, "ticket_number", ticket.TicketNum, "operation", "storage_read")
		return
	}
	if incident == nil {
		incident = &storage.TicketRecoveryIncident{ChannelID: ticketChannel, Guild: guild, CreatedAt: time.Now().UnixMilli()}
	}
	incident.Status = event.status()
	incident.UpdatedAt = time.Now().UnixMilli()
	incident.NotificationPending = true
	if err := h.Store.SaveTicketRecoveryIncident(ctx, *incident); err != nil {
		slog.Warn("ticket Admin Log incident", "guild", guild, "ticket_number", ticket.TicketNum, "operation", "storage_write")
		return
	}
	h.deliverAdminLog(ctx, s, ticket, event.status())
}

func (h *handler) deliverAdminLog(ctx context.Context, s *discordgo.Session, ticket *storage.TicketInfo, status string) {
	incident, err := h.Store.TicketRecoveryIncident(ctx, ticket.ChannelID)
	if err != nil || incident == nil || !incident.NotificationPending || incident.NotificationAttempts >= maxAdminLogAttempts {
		return
	}
	if incident.MessageID == "" && incident.CreateUncertain {
		return
	}
	cfg, err := h.Store.GetAdminLogConfig(ctx, ticket.Guild)
	if err != nil || cfg.ChannelID == "" {
		return
	}
	if _, err := logs_config.VerifyAdminLogDestination(ctx, s, ticket.Guild, h.BotID, cfg); err != nil {
		slog.Warn("ticket Admin Log delivery skipped", "guild", ticket.Guild, "ticket_number", ticket.TicketNum, "operation", "audience_unverified")
		return
	}
	content := fmt.Sprintf("Ticket #%d: %s.", ticket.TicketNum, status)
	components := recoveryNoticeComponents(ticket.ChannelID, status)
	confirmedDeleted := false
	if incident.MessageID != "" {
		if incident.AdminChannelID != cfg.ChannelID {
			return
		}
		_, err = s.ChannelMessageEditComplex(&discordgo.MessageEdit{ID: incident.MessageID, Channel: incident.AdminChannelID, Content: &content, Components: &components, AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}}, discordgo.WithContext(ctx))
		if unknownMessage(err) {
			// Only this exact Discord response authorizes replacing a known notice.
			incident.MessageID = ""
			confirmedDeleted = true
		} else if err != nil {
			h.persistNoticeFailure(ctx, incident)
			return
		} else {
			_ = h.Store.UpdateTicketRecoveryNotice(ctx, ticket.ChannelID, cfg.ChannelID, incident.MessageID, false, 0, time.Now().UnixMilli())
			return
		}
	}
	if incident.AdminChannelID != "" && incident.MessageID == "" && !confirmedDeleted {
		// A changed destination is not evidence that the old message was deleted.
		return
	}
	message, sendErr := s.ChannelMessageSendComplex(cfg.ChannelID, &discordgo.MessageSend{
		Content: content, Components: components,
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	}, discordgo.WithContext(ctx))
	if sendErr != nil {
		// A create may have succeeded even when its response was lost. Keep the
		// incident closed to blind create retries.
		_ = h.Store.MarkTicketRecoveryCreateUncertain(ctx, ticket.ChannelID, time.Now().UnixMilli())
		return
	}
	if message == nil || message.ID == "" {
		_ = h.Store.MarkTicketRecoveryCreateUncertain(ctx, ticket.ChannelID, time.Now().UnixMilli())
		return
	}
	_ = h.Store.UpdateTicketRecoveryNotice(ctx, ticket.ChannelID, cfg.ChannelID, message.ID, false, 0, time.Now().UnixMilli())
}

func (h *handler) persistNoticeFailure(ctx context.Context, incident *storage.TicketRecoveryIncident) {
	attempts := incident.NotificationAttempts + 1
	_ = h.Store.UpdateTicketRecoveryNotice(ctx, incident.ChannelID, incident.AdminChannelID, incident.MessageID, attempts < maxAdminLogAttempts, attempts, time.Now().UnixMilli())
}

func recoveryNoticeComponents(channel, status string) []discordgo.MessageComponent {
	if status == "resolved" {
		return []discordgo.MessageComponent{}
	}
	return []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.Button{CustomID: "ticket_recovery_review:" + channel, Label: "Open ticket review", Style: discordgo.PrimaryButton},
	}}}
}

func unknownMessage(err error) bool {
	var rest *discordgo.RESTError
	return errors.As(err, &rest) && rest.Response != nil && rest.Response.StatusCode == http.StatusNotFound && rest.Message != nil && rest.Message.Code == 10008
}

func (h *handler) reconcileAdminLog(ctx context.Context, s *discordgo.Session) {
	incidents, err := h.Store.TicketRecoveryIncidentsForReconciliation(ctx, 25)
	if err != nil {
		return
	}
	for _, incident := range incidents {
		if ctx.Err() != nil {
			return
		}
		ticket, err := h.Store.GetTicket(ctx, incident.ChannelID)
		if err != nil || ticket == nil || ticket.Guild != incident.Guild {
			continue
		}
		status := incident.Status
		if ticket.Status == "closed" && status != "resolved" {
			status = "resolved"
			if err := h.Store.SaveTicketRecoveryIncident(ctx, storage.TicketRecoveryIncident{ChannelID: incident.ChannelID, Guild: incident.Guild, Status: status, UpdatedAt: time.Now().UnixMilli()}); err != nil {
				continue
			}
			updated, err := h.Store.TicketRecoveryIncident(ctx, incident.ChannelID)
			if err != nil || updated == nil {
				continue
			}
			incident = *updated
		}
		for incident.NotificationPending && incident.NotificationAttempts < maxAdminLogAttempts && ctx.Err() == nil {
			previousAttempts := incident.NotificationAttempts
			h.deliverAdminLog(ctx, s, ticket, status)
			updated, err := h.Store.TicketRecoveryIncident(ctx, incident.ChannelID)
			if err != nil || updated == nil || !updated.NotificationPending || updated.NotificationAttempts <= previousAttempts {
				break
			}
			incident = *updated
			timer := time.NewTimer(100 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

func (h *handler) reviewRecoveryIncident(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, channel string) error {
	deny := "Ticket review unavailable. Check the current ticket and Admin Log configuration."
	if i == nil {
		return errors.New("ticket review interaction unavailable")
	}
	if h.Store == nil || i.Member == nil || i.Member.User == nil || i.Member.Permissions&discordgo.PermissionAdministrator == 0 || i.GuildID == "" || i.Message == nil {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: deny, Flags: discordgo.MessageFlagsEphemeral}})
	}
	incident, err := h.Store.TicketRecoveryIncident(ctx, channel)
	cfg, cfgErr := h.Store.GetAdminLogConfig(ctx, i.GuildID)
	ticket, ticketErr := h.Store.GetTicket(ctx, channel)
	if err != nil || cfgErr != nil || ticketErr != nil || incident == nil || ticket == nil || ticket.Guild != i.GuildID || incident.Guild != i.GuildID || incident.Status == "resolved" || incident.MessageID != i.Message.ID || incident.AdminChannelID != i.ChannelID || cfg.ChannelID != i.ChannelID || !h.Store.IsModuleEnabled(ctx, i.GuildID, "tickets") {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: deny, Flags: discordgo.MessageFlagsEphemeral}})
	}
	if _, err := logs_config.VerifyAdminLogDestination(ctx, s, i.GuildID, h.BotID, cfg); err != nil {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: deny, Flags: discordgo.MessageFlagsEphemeral}})
	}
	if ticket.Status == "closed" {
		if incident.Status != "resolved" {
			h.adminLog(ctx, s, i.GuildID, channel, adminLogRecoveryCompleted)
		}
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: deny, Flags: discordgo.MessageFlagsEphemeral}})
	}
	content := fmt.Sprintf("Ticket #%d needs administrator review. Open <#%s> and inspect its current state before taking action.", ticket.TicketNum, ticket.ChannelID)
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: content, Flags: discordgo.MessageFlagsEphemeral}})
}
