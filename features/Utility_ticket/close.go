package utility_ticket

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/storage"
)

type closeRequest struct{ guild, channel, closer, reason string }

func (h *handler) start(ctx context.Context, s *discordgo.Session) error {
	h.lifecycle = ctx
	if h.Store == nil {
		return errors.New("ticket requires SQLite")
	}
	rows, err := h.Store.SQL().QueryContext(ctx, `SELECT t.guild,t.channel_id,a.closer,a.reason FROM tickets t
 JOIN ticket_archives a ON t.channel_id=a.channel_id WHERE t.status='open' AND a.archived=1 AND (? OR t.guild=?)`, h.Config.MultiGuild, h.Config.GuildID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var jobs []closeRequest
	for rows.Next() {
		var j closeRequest
		if err := rows.Scan(&j.guild, &j.channel, &j.closer, &j.reason); err != nil {
			return err
		}
		jobs = append(jobs, j)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(jobs) > 0 {
		h.workers.Add(1)
		go func() {
			defer h.workers.Done()
			for _, j := range jobs {
				if ctx.Err() != nil {
					return
				}
				if h.Store.IsModuleEnabled(ctx, j.guild, "tickets") && h.Store.IsModuleEnabled(ctx, j.guild, "ticket_transcripts") {
					h.queueClose(s, j, nil)
				}
			}
		}()
	}
	return nil
}

func (h *handler) checkCloser(ctx context.Context, i *discordgo.InteractionCreate) (string, error) {
	const denied = "เฉพาะเจ้าของ Ticket ทีมสนับสนุน หรือผู้ดูแลเท่านั้นที่ปิด Ticket ได้"
	if i.Member == nil || i.Member.User == nil || i.Member.User.ID == "" {
		return denied, nil
	}
	t, err := h.Store.GetTicket(ctx, i.ChannelID)
	if err != nil {
		return "", err
	}
	if t == nil || t.Guild != i.GuildID || t.Status != "open" {
		return denied, nil
	}
	if t.OwnerID == i.Member.User.ID || i.Member.Permissions&discordgo.PermissionAdministrator != 0 {
		return "", nil
	}
	cfg, err := h.Store.GetTicketConfig(ctx, i.GuildID)
	if err != nil {
		return "", err
	}
	if cfg.SupportRole != "" && cfg.SupportRole != i.GuildID && slices.Contains(i.Member.Roles, cfg.SupportRole) {
		return "", nil
	}
	return denied, nil
}

func (h *handler) startTicketClose(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, reason string) (string, error) {
	if denial, err := h.checkCloser(ctx, i); denial != "" || err != nil {
		return denial, err
	}
	if h.Store.IsModuleEnabled(ctx, i.GuildID, "ticket_no_archive") {
		if i.Type == discordgo.InteractionApplicationCommand {
			feature.SetComponents(ctx, []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
				discordgo.Button{CustomID: "ticket_close_no_archive", Label: "ยืนยันลบห้องโดยไม่เก็บประวัติ", Style: discordgo.DangerButton},
				discordgo.Button{CustomID: "ticket_close_cancel", Label: "ยกเลิก", Style: discordgo.SecondaryButton},
			}}})
			return "ห้องนี้จะถูกลบถาวรโดยไม่บันทึกประวัติ", nil
		}
		return "นโยบายเปลี่ยนแล้ว กรุณากดปิด Ticket ใหม่", nil
	}
	req := closeRequest{i.GuildID, i.ChannelID, i.Member.User.ID, reason}
	if !h.Config.TicketTranscriptsEnabled && !h.Config.MessageLogsEnabled {
		return "กรุณาให้ผู้ดูแลเปิด Message Content Intent แล้วเริ่มบอทใหม่ หรือเลือกนโยบายไม่เก็บประวัติใน /setup", nil
	}
	if !h.Store.IsModuleEnabled(ctx, i.GuildID, "tickets") || !h.Store.IsModuleEnabled(ctx, i.GuildID, "ticket_transcripts") {
		return "ยังปิด Ticket ไม่ได้ ให้ผู้ดูแลเลือกนโยบายเก็บประวัติใน /setup ห้องนี้จะยังอยู่", nil
	}
	if !h.queueClose(s, req, i.Interaction) {
		return "กำลังปิด Ticket นี้อยู่", nil
	}
	return "กำลังบันทึกประวัติ ระบบจะลบห้องเมื่อส่งไฟล์สำเร็จ", nil
}

func (h *handler) queueClose(s *discordgo.Session, req closeRequest, interaction *discordgo.Interaction) bool {
	guild, channel := req.guild, req.channel
	if _, busy := h.active.LoadOrStore(channel, true); busy {
		return false
	}
	h.workers.Add(1)
	go func() {
		defer h.workers.Done()
		defer h.active.Delete(channel)
		ctx, cancel := context.WithTimeout(h.lifecycle, 3*time.Minute)
		defer cancel()
		if err := h.closeTicket(ctx, s, req, interaction == nil); err != nil {
			// Discord errors may include private request/response bodies.
			slog.Error("ticket close incomplete", "guild", guild, "ticket", channel, "step", err.Error())
			if h.lifecycle.Err() == nil && interaction != nil {
				noticeCtx, stop := context.WithTimeout(h.lifecycle, 5*time.Second)
				defer stop()
				_, _ = s.FollowupMessageCreate(interaction, true, &discordgo.WebhookParams{
					Content: "ปิด Ticket ไม่สำเร็จ โปรดตรวจสิทธิ์อ่านประวัติ ห้อง log หรือ DM แล้วลองปิดอีกครั้ง",
					Flags:   discordgo.MessageFlagsEphemeral,
				}, discordgo.WithContext(noticeCtx))
			}
		}
	}()
	return true
}

func unknownChannel(err error) bool {
	var rest *discordgo.RESTError
	return errors.As(err, &rest) && rest.Message != nil && rest.Message.Code == 10003
}

// Only return operation names here. Never include Discord payloads or the close reason in logs.
func (h *handler) closeTicket(ctx context.Context, s *discordgo.Session, req closeRequest, recovering bool) error {
	guild, channel := req.guild, req.channel
	t, err := h.Store.GetTicket(ctx, channel)
	if err != nil || t == nil || t.Guild != guild || t.Status != "open" {
		return errors.New("lookup")
	}
	ch, err := s.Channel(channel, discordgo.WithContext(ctx))
	if recovering && unknownChannel(err) {
		return h.markClosed(ctx, channel)
	}
	if err != nil || ch == nil || ch.GuildID != guild {
		return errors.New("channel")
	}
	if (!h.Config.TicketTranscriptsEnabled && !h.Config.MessageLogsEnabled) || !h.Store.IsModuleEnabled(ctx, guild, "tickets") || !h.Store.IsModuleEnabled(ctx, guild, "ticket_transcripts") {
		return errors.New("message content intent")
	}
	allowed, err := featureutil.BotHasChannelPermissions(ctx, s, guild, h.BotID, ch, discordgo.PermissionViewChannel|discordgo.PermissionReadMessageHistory)
	if err != nil || !allowed {
		return errors.New("read permissions")
	}
	var digest, destination, latest, previousCloser, previousReason string
	var sent int
	var archived bool
	err = h.Store.SQL().QueryRowContext(ctx, `SELECT digest,destination,latest_id,sent,archived,closer,reason FROM ticket_archives WHERE channel_id=?`, channel).Scan(&digest, &destination, &latest, &sent, &archived, &previousCloser, &previousReason)
	if err != nil && err != sql.ErrNoRows {
		return errors.New("read checkpoint")
	}
	messages, newest, err := readTranscript(ctx, s, channel)
	if err != nil {
		return errors.New("read transcript")
	}
	current := transcriptDigest(messages)
	if recovering && (!archived || current != digest || latest != newest) {
		return errors.New("history changed since archive")
	}
	if !recovering {
		parts, err := splitTranscriptMessages(guild, channel, t.TicketNum, t.OwnerID, req.closer, req.reason, messages)
		if err != nil {
			return errors.New("render transcript")
		}
		// Resume a partial upload only if the rendered part boundaries still match.
		hash := sha256.New()
		for _, part := range parts {
			hash.Write(part)
		}
		partial := fmt.Sprintf("%s:partial:%x", current, hash.Sum(nil))
		expected := partial
		if archived {
			expected = current
		}
		target, dmOnly, err := h.destination(ctx, s, t)
		if err != nil {
			return err
		}
		if expected != digest || target != destination || newest != latest || req.closer != previousCloser || req.reason != previousReason {
			sent = 0
			archived = false
			_, err = h.Store.SQL().ExecContext(ctx, `INSERT OR REPLACE INTO ticket_archives(channel_id,digest,destination,latest_id,closer,reason,parts) VALUES(?,?,?,?,?,?,?)`, channel, partial, target, newest, req.closer, req.reason, len(parts))
			if err != nil {
				return errors.New("prepare checkpoint")
			}
		}
		for i := sent; !archived && i < len(parts); i++ {
			if err := sendPart(ctx, s, target, t.TicketNum, parts, i); err != nil {
				return errors.New("send archive")
			}
			_, err = h.Store.SQL().ExecContext(ctx, `UPDATE ticket_archives SET sent=?, archived=(parts=?), digest=CASE WHEN parts=? THEN ? ELSE digest END WHERE channel_id=?`, i+1, i+1, i+1, current, channel)
			if err != nil {
				return errors.New("save checkpoint")
			}
		}
		if !dmOnly && !archived {
			if err := sendCopy(ctx, s, t, parts); err != nil {
				slog.Warn("ticket DM unavailable, archive delivered", "ticket", channel, "guild", guild)
			}
		}
	}
	verified, lastID, err := readTranscript(ctx, s, channel)
	if err != nil || lastID != newest || transcriptDigest(verified) != current {
		return errors.New("verify transcript")
	}
	last, err := s.ChannelMessages(channel, 1, "", "", "", discordgo.WithContext(ctx))
	if err != nil || (len(last) == 0 && newest != "") || (len(last) > 0 && (last[0] == nil || last[0].ID != newest)) {
		return errors.New("verify latest message")
	}
	if _, err = s.ChannelDelete(channel, discordgo.WithContext(ctx)); err != nil && !unknownChannel(err) {
		return errors.New("delete channel")
	}
	return h.markClosed(ctx, channel)
}

func (h *handler) markClosed(ctx context.Context, channel string) error {
	if err := h.Store.CloseTicket(ctx, channel); err != nil {
		return errors.New("record closure")
	}
	return nil
}

func (h *handler) destination(ctx context.Context, s *discordgo.Session, t *storage.TicketInfo) (string, bool, error) {
	logs, err := h.Store.AllLogChannels(ctx, t.Guild)
	if err != nil {
		return "", false, errors.New("read destination")
	}
	if target := storage.TicketLogTarget(logs); target != "" {
		if target == t.ChannelID {
			return "", false, errors.New("archive target is ticket")
		}
		logChannel, err := s.Channel(target, discordgo.WithContext(ctx))
		if err != nil || logChannel == nil || logChannel.GuildID != t.Guild {
			return "", false, errors.New("verify archive guild")
		}
		return target, false, nil
	}
	dm, err := s.UserChannelCreate(t.OwnerID, discordgo.WithContext(ctx))
	if err != nil || dm == nil || dm.ID == "" {
		return "", false, errors.New("open DM")
	}
	return dm.ID, true, nil
}

func sendCopy(ctx context.Context, s *discordgo.Session, t *storage.TicketInfo, parts [][]byte) error {
	dm, err := s.UserChannelCreate(t.OwnerID, discordgo.WithContext(ctx))
	if err != nil || dm == nil {
		return errors.New("open DM")
	}
	for i := range parts {
		if err := sendPart(ctx, s, dm.ID, t.TicketNum, parts, i); err != nil {
			return err
		}
	}
	return nil
}

func sendPart(ctx context.Context, s *discordgo.Session, target string, num int, parts [][]byte, i int) error {
	msg, err := s.ChannelMessageSendComplex(target, &discordgo.MessageSend{
		Content: fmt.Sprintf("ประวัติ Ticket #%04d (%d/%d)", num, i+1, len(parts)),
		Files:   []*discordgo.File{{Name: fmt.Sprintf("ticket-%04d-%03d.html", num, i+1), Reader: bytes.NewReader(parts[i])}},
	}, discordgo.WithContext(ctx))
	if err != nil || msg == nil || msg.ID == "" {
		return errors.New("send transcript")
	}
	return nil
}

// This path is exclusive to a fresh, explicit no-archive confirmation.
// Recovery and legacy confirmations must never fall back to deleting a room.
func (h *handler) deleteWithoutArchive(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) error {
	if _, busy := h.active.LoadOrStore(i.ChannelID, true); busy {
		return errors.New("close in progress")
	}
	defer h.active.Delete(i.ChannelID)
	if denial, err := h.checkCloser(ctx, i); err != nil || denial != "" {
		return errors.New("not authorized")
	}
	ch, err := s.Channel(i.ChannelID, discordgo.WithContext(ctx))
	if err != nil || ch == nil || ch.ID != i.ChannelID || ch.GuildID != i.GuildID {
		return errors.New("channel")
	}
	settings, err := h.Store.GetGuildModules(ctx, i.GuildID)
	if err != nil || !settings["tickets"] || !settings["ticket_no_archive"] || settings["ticket_transcripts"] {
		return errors.New("no archive not authorized")
	}
	if _, err := s.ChannelDelete(i.ChannelID, discordgo.WithContext(ctx)); err != nil {
		return errors.New("delete channel")
	}
	return h.markClosed(ctx, i.ChannelID)
}
