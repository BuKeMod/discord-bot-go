package utility_ticket

import (
	"context"
	"errors"
	"strings"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
)

func ticketAdministrator(i *discordgo.InteractionCreate) bool {
	return i.Member != nil && i.Member.User != nil && i.Member.Permissions&discordgo.PermissionAdministrator != 0
}

func (h *handler) archivedTicket(ctx context.Context, i *discordgo.InteractionCreate) (digest, latest string, err error) {
	if !ticketAdministrator(i) || !h.Store.IsModuleEnabled(ctx, i.GuildID, "tickets") {
		return "", "", errors.New("archive deletion not authorized")
	}
	err = h.Store.SQL().QueryRowContext(ctx, `SELECT a.digest,a.latest_id FROM ticket_archives a
		JOIN tickets t ON t.channel_id=a.channel_id WHERE t.guild=? AND t.channel_id=?
		AND t.status='closed' AND a.archived=1 AND a.sent=a.parts AND a.parts>0`, i.GuildID, i.ChannelID).Scan(&digest, &latest)
	return digest, latest, err
}

func (h *handler) prepareArchiveDeletion(ctx context.Context, i *discordgo.InteractionCreate) (string, error) {
	digest, _, err := h.archivedTicket(ctx, i)
	if err != nil || !currentArchiveDigest(digest) {
		return "เฉพาะ Administrator สามารถลบห้อง Ticket ที่ปิดและบันทึกประวัติครบแล้วได้", nil
	}
	feature.SetComponents(ctx, []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.Button{CustomID: "ticket_delete_archived:" + digest, Label: "ยืนยันลบห้องถาวร", Style: discordgo.DangerButton},
	}}})
	return "ตรวจประวัติและห้องต้นฉบับก่อนยืนยัน การลบห้องเป็นการถาวร", nil
}

func (h *handler) deleteArchivedTicket(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, confirmedDigest string) error {
	if _, busy := h.active.LoadOrStore(i.ChannelID, true); busy {
		return errors.New("ticket operation in progress")
	}
	defer h.active.Delete(i.ChannelID)
	digest, latest, err := h.archivedTicket(ctx, i)
	if err != nil || !currentArchiveDigest(digest) || confirmedDigest != digest {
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
	if err != nil || newest != latest || transcriptDigest(messages) != digest {
		return errors.New("history changed since archive")
	}
	ticket, err := h.Store.GetTicket(ctx, i.ChannelID)
	if err != nil || ticket == nil || ticket.Guild != i.GuildID || !h.liveTicketCloser(ctx, s, ticket, i.Member.User.ID, true) {
		return errTicketCloserRevoked
	}
	if _, err := s.ChannelDelete(i.ChannelID, discordgo.WithContext(ctx)); err != nil && !unknownChannel(err) {
		return errors.New("delete archived channel")
	}
	return nil
}

func currentArchiveDigest(digest string) bool {
	return len(digest) == len("v2:")+64 && strings.HasPrefix(digest, "v2:")
}
