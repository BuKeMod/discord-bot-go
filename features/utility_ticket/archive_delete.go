package utility_ticket

import (
	"context"
	"errors"
	"log/slog"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
)

func ticketAdministrator(i *discordgo.InteractionCreate) bool {
	return i.Member != nil && i.Member.User != nil && i.Member.Permissions&discordgo.PermissionAdministrator != 0
}

func (h *handler) archivedTicket(ctx context.Context, i *discordgo.InteractionCreate) (archiveCheckpoint, error) {
	if !ticketAdministrator(i) || !h.Store.IsModuleEnabled(ctx, i.GuildID, "tickets") {
		return archiveCheckpoint{}, errors.New("archive deletion not authorized")
	}
	ticket, err := h.Store.GetTicket(ctx, i.ChannelID)
	if err != nil || ticket == nil || ticket.Guild != i.GuildID || ticket.Status != "closed" {
		return archiveCheckpoint{}, errors.New("archive deletion not authorized")
	}
	checkpoint, err := h.archiveCheckpoint(ctx, i.ChannelID)
	if err != nil {
		return archiveCheckpoint{}, err
	}
	if !checkpoint.archived {
		return archiveCheckpoint{}, errors.New("archive incomplete")
	}
	return checkpoint, nil
}

func (h *handler) prepareArchiveDeletion(ctx context.Context, i *discordgo.InteractionCreate) (string, error) {
	checkpoint, err := h.archivedTicket(ctx, i)
	if errors.Is(err, errArchiveConflict) {
		slog.Warn("ticket archive requires administrator review", "guild", i.GuildID, "ticket", i.ChannelID)
		return "หลักฐานเก็บประวัติขัดแย้งกัน กรุณาให้ผู้ดูแลตรวจสอบ ห้องเดิมยังอยู่", nil
	}
	if err != nil {
		return "เฉพาะ Administrator สามารถลบห้อง Ticket ที่ปิดและบันทึกประวัติครบแล้วได้", nil
	}
	feature.SetComponents(ctx, []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.Button{CustomID: "ticket_delete_archived:" + checkpoint.digest, Label: "ยืนยันลบห้องถาวร", Style: discordgo.DangerButton},
	}}})
	return "ตรวจประวัติและห้องต้นฉบับก่อนยืนยัน การลบห้องเป็นการถาวร", nil
}

func (h *handler) deleteArchivedTicket(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, confirmedDigest string) error {
	if _, busy := h.active.LoadOrStore(i.ChannelID, true); busy {
		return errors.New("ticket operation in progress")
	}
	defer h.active.Delete(i.ChannelID)
	checkpoint, err := h.archivedTicket(ctx, i)
	if errors.Is(err, errArchiveConflict) {
		slog.Warn("ticket archive requires administrator review", "guild", i.GuildID, "ticket", i.ChannelID)
		return err
	}
	if err != nil || confirmedDigest != checkpoint.digest {
		return errors.New("invalid archive confirmation")
	}
	release := h.acquireArchiveSlot(ctx, false)
	if release == nil {
		return errors.New("archive checks busy")
	}
	defer release()
	ch, err := s.Channel(i.ChannelID, discordgo.WithContext(ctx))
	if err != nil || !ticketTextChannel(ch, i.ChannelID, i.GuildID) || ch.NSFW {
		return errors.New("verify archive channel")
	}
	allowed, err := featureutil.BotHasChannelPermissions(ctx, s, i.GuildID, h.BotID, ch, discordgo.PermissionViewChannel|discordgo.PermissionReadMessageHistory)
	if err != nil || !allowed {
		return errors.New("verify archive read permissions")
	}
	messages, newest, err := readTranscript(ctx, s, i.ChannelID)
	if err != nil || newest != checkpoint.latest || transcriptDigest(messages) != checkpoint.digest {
		return errors.New("history changed since archive")
	}
	ticket, err := h.Store.GetTicket(ctx, i.ChannelID)
	if err != nil || ticket == nil || ticket.Guild != i.GuildID || !h.liveTicketCloser(ctx, s, ticket, i.Member.User.ID, true) {
		return errTicketCloserRevoked
	}
	target, _, err := h.destination(ctx, s, ticket)
	if err != nil || !checkpoint.completeFor(transcriptDigest(messages), newest, target) {
		return errors.New("archive destination changed")
	}
	if err := verifyLatestMessage(ctx, s, ticket.ChannelID, newest); err != nil {
		return err
	}
	if _, err := s.ChannelDelete(i.ChannelID, discordgo.WithContext(ctx)); err != nil && !unknownChannel(err) {
		return errors.New("delete archived channel")
	}
	return nil
}
