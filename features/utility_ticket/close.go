package utility_ticket

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/storage"
)

type closeRequest struct {
	guild, channel, closer, reason string
	rebuild                        bool
	rebuildID                      string
}

func (h *handler) start(ctx context.Context, s *discordgo.Session) error {
	h.lifecycle = ctx
	if h.Store == nil {
		return errors.New("ticket requires SQLite")
	}
	rows, err := h.Store.SQL().QueryContext(ctx, `SELECT t.guild,t.channel_id,a.closer,a.reason FROM tickets t
		JOIN ticket_archives a ON t.channel_id=a.channel_id WHERE t.status='open'`)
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
	h.workers.Add(2)
	go func() {
		defer h.workers.Done()
		if err := h.reconcileDeletedTickets(ctx, s); err != nil && ctx.Err() == nil {
			slog.Warn("ticket deletion reconciliation pending")
		}
		for _, j := range jobs {
			if ctx.Err() != nil {
				return
			}
			checkpoint, err := h.archiveCheckpoint(ctx, j.channel)
			if err != nil {
				h.recordArchiveReview(ctx, s, j.guild, j.channel)
				continue
			}
			if checkpoint.archived && h.Store.IsModuleEnabled(ctx, j.guild, "tickets") {
				h.queueClose(s, j, nil)
			}
		}
	}()
	go func() {
		defer h.workers.Done()
		h.reconcileAdminLog(ctx, s)
	}()
	return nil
}

func (h *handler) reconcileDeletedTickets(ctx context.Context, s *discordgo.Session) error {
	rows, err := h.Store.SQL().QueryContext(ctx, `SELECT guild,channel_id FROM ticket_delete_intents`)
	if err != nil {
		return err
	}
	var intents [][2]string
	for rows.Next() {
		var record [2]string
		if err := rows.Scan(&record[0], &record[1]); err != nil {
			rows.Close()
			return err
		}
		intents = append(intents, record)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, record := range intents {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		guild, channel := record[0], record[1]
		if !h.Store.GuildAllowed(guild) {
			continue
		}
		lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err := s.Channel(channel, discordgo.WithContext(lookupCtx))
		cancel()
		if unknownChannel(err) {
			if err := h.markClosed(ctx, channel); err != nil {
				slog.Warn("could not reconcile closed ticket", "guild", guild, "ticket", channel)
			}
		}
	}
	return nil
}

func (h *handler) checkCloser(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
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
	ch, err := s.Channel(t.ChannelID, discordgo.WithContext(ctx))
	if err != nil {
		return "", err
	}
	allowed, err := h.ticketSupport(ctx, t, ch, i.Member.User.ID, i.Member.Roles)
	if err != nil {
		return "", err
	}
	if allowed {
		return "", nil
	}
	return denied, nil
}

func (h *handler) startTicketClose(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, reason string) (string, error) {
	if denial, err := h.checkCloser(ctx, s, i); denial != "" || err != nil {
		if err != nil || i.Type != discordgo.InteractionApplicationCommand || !ticketAdministrator(i) {
			return denial, err
		}
		return h.reviewArchiveRebuild(ctx, s, i)
	}
	remove, issue := h.checkClose(ctx, s, i)
	if issue != "" {
		msg, rows := blocked(i, issue)
		feature.SetComponents(ctx, rows)
		feature.SetEmbed(ctx, &discordgo.MessageEmbed{Title: "ยังปิดคำขอไม่ได้", Description: msg, Color: 0xFEE75C})
		return "ยังปิดคำขอไม่ได้ · " + msg, nil
	}
	if remove {
		if i.Type == discordgo.InteractionApplicationCommand {
			token := h.issueNoArchiveConfirmation(i)
			if token == "" {
				return "สร้างคำยืนยันไม่ได้ กรุณาลองปิดคำขออีกครั้ง", nil
			}
			feature.SetComponents(ctx, []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
				discordgo.Button{CustomID: "ticket_close_no_archive:" + token, Label: "ยืนยันลบห้องโดยไม่เก็บประวัติ", Style: discordgo.DangerButton},
				discordgo.Button{CustomID: "ticket_close_cancel", Label: "ยกเลิก", Style: discordgo.SecondaryButton},
			}}})
			return "ห้องนี้จะถูกลบถาวรโดยไม่บันทึกประวัติ", nil
		}
		return "นโยบายเปลี่ยนแล้ว กรุณากดปิดคำขอใหม่", nil
	}
	req := closeRequest{guild: i.GuildID, channel: i.ChannelID, closer: i.Member.User.ID, reason: reason}
	if !h.queueClose(s, req, i.Interaction) {
		return "คำขอนี้กำลังปิดหรือระบบบันทึกประวัติกำลังทำงานเต็ม กรุณาลองอีกครั้ง", nil
	}
	return "กำลังบันทึกประวัติ ระบบจะเก็บห้องไว้หลังปิดคำขอ", nil
}

func (h *handler) reviewArchiveRebuild(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	if !ticketAdministrator(i) || i.GuildID == "" || i.ChannelID == "" {
		return "เฉพาะ Administrator เท่านั้น", nil
	}
	t, err := h.Store.GetTicket(ctx, i.ChannelID)
	if err != nil || t == nil || t.Guild != i.GuildID || t.Status != "closed" {
		return "ไม่พบ Ticket ที่ปิดแล้วในเซิร์ฟเวอร์นี้", nil
	}
	if _, busy := h.active.Load(i.ChannelID); busy {
		return "Ticket กำลังทำงาน กรุณาลองใหม่ภายหลัง", nil
	}
	checkpoint, err := h.archiveCheckpointSnapshot(ctx, i.ChannelID)
	if err != nil {
		return "ตรวจสถานะประวัติไม่สำเร็จ", nil
	}
	messages, latest, err := readTranscript(ctx, s, i.ChannelID)
	if err != nil {
		return "อ่านประวัติ Ticket ไม่สำเร็จ ห้องเดิมยังอยู่", nil
	}
	target, _, err := h.destination(ctx, s, t)
	if err != nil {
		return "ตรวจปลายทางประวัติไม่สำเร็จ ห้องเดิมยังอยู่", nil
	}
	if checkpoint.archived && checkpoint.completeFor(transcriptDigest(messages), latest, target) {
		return "ประวัติครบและตรงกับ Ticket ปัจจุบันแล้ว", nil
	}
	revision := transcriptDigest(messages)
	if checkpoint.valid() && !checkpoint.archived && strings.HasPrefix(checkpoint.digest, revision+":partial:") && checkpoint.latest == latest && checkpoint.destination == target {
		if !h.queueClose(s, closeRequest{guild: i.GuildID, channel: i.ChannelID, closer: i.Member.User.ID, reason: "resume"}, i.Interaction) {
			return "Ticket กำลังทำงาน กรุณาลองใหม่ภายหลัง", nil
		}
		return fmt.Sprintf("กำลังส่งต่อชุดประวัติที่ค้างไว้ที่ %s", featureutil.ChannelLabel(target)), nil
	}
	token := h.issueRebuildConfirmation(i, checkpoint, transcriptDigest(messages), latest, target)
	if token == "" {
		return "สร้างคำยืนยันไม่ได้ กรุณาลองอีกครั้ง", nil
	}
	feature.SetComponents(ctx, []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.Button{CustomID: "ticket_rebuild_confirm:" + token, Label: "ยืนยันสร้างประวัติใหม่", Style: discordgo.DangerButton},
		discordgo.Button{CustomID: "ticket_close_cancel", Label: "ยกเลิก", Style: discordgo.SecondaryButton},
	}}})
	return fmt.Sprintf("จะสร้างชุดประวัติใหม่ทั้งหมดที่ %s. ไฟล์ซ้ำอาจเกิดขึ้นได้ และไฟล์/ใบรับเดิมจะถูกเก็บไว้. คำยืนยันใช้ได้ 5 นาที.", featureutil.ChannelLabel(target)), nil
}

func (h *handler) issueRebuildConfirmation(i *discordgo.InteractionCreate, checkpoint archiveCheckpoint, revision, latest, destination string) string {
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return ""
	}
	token := hex.EncodeToString(nonce[:])
	h.rebuildConfirmations.Store(token, rebuildConfirmation{guild: i.GuildID, channel: i.ChannelID, actor: i.Member.User.ID, checkpoint: checkpoint, revision: revision, latest: latest, destination: destination, expires: time.Now().Add(5 * time.Minute)})
	return token
}

func (h *handler) confirmArchiveRebuild(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, token string) error {
	value, ok := h.rebuildConfirmations.LoadAndDelete(token)
	if !ok {
		return errors.New("stale recovery confirmation")
	}
	p, ok := value.(rebuildConfirmation)
	if !ok || time.Now().After(p.expires) || i.GuildID != p.guild || i.ChannelID != p.channel || i.Member == nil || i.Member.User == nil || i.Member.User.ID != p.actor || !ticketAdministrator(i) {
		return errors.New("recovery confirmation denied")
	}
	if _, busy := h.active.LoadOrStore(i.ChannelID, true); busy {
		return errors.New("close in progress")
	}
	reserved := true
	defer func() {
		if reserved {
			h.active.Delete(i.ChannelID)
		}
	}()
	t, err := h.Store.GetTicket(ctx, i.ChannelID)
	if err != nil || t == nil || t.Guild != i.GuildID || t.Status != "closed" || !h.liveTicketCloser(ctx, s, t, p.actor, true) {
		return errTicketCloserRevoked
	}
	checkpoint, err := h.archiveCheckpointSnapshot(ctx, i.ChannelID)
	if err != nil || checkpoint != p.checkpoint {
		return errors.New("stale archive checkpoint")
	}
	messages, latest, err := readTranscript(ctx, s, i.ChannelID)
	if err != nil || transcriptDigest(messages) != p.revision || latest != p.latest {
		return errors.New("stale transcript")
	}
	target, _, err := h.destination(ctx, s, t)
	if err != nil || target != p.destination {
		return errors.New("stale destination")
	}
	if !h.queueCloseReserved(s, closeRequest{guild: i.GuildID, channel: i.ChannelID, closer: p.actor, reason: "สร้างประวัติใหม่โดยผู้ดูแล", rebuild: true, rebuildID: token}, i.Interaction) {
		return errors.New("close in progress")
	}
	reserved = false
	return nil
}

func (h *handler) queueClose(s *discordgo.Session, req closeRequest, interaction *discordgo.Interaction) bool {
	channel := req.channel
	if _, busy := h.active.LoadOrStore(channel, true); busy {
		return false
	}
	return h.queueCloseReserved(s, req, interaction)
}

func (h *handler) queueCloseReserved(s *discordgo.Session, req closeRequest, interaction *discordgo.Interaction) bool {
	guild, channel := req.guild, req.channel
	release := h.acquireArchiveSlot(h.lifecycle, interaction == nil)
	if release == nil {
		h.active.Delete(channel)
		return false
	}
	h.workers.Add(1)
	go func() {
		defer h.workers.Done()
		defer h.active.Delete(channel)
		defer release()
		ctx, cancel := context.WithTimeout(h.lifecycle, 3*time.Minute)
		defer cancel()
		if req.rebuild {
			h.adminLog(ctx, s, guild, channel, adminLogRecoveryStarted)
		}
		err := h.closeTicket(ctx, s, req, interaction == nil)
		if err != nil {
			// Discord errors may include private request/response bodies.
			if errors.Is(err, errArchiveConflict) || req.rebuild {
				h.recordArchiveReview(h.lifecycle, s, guild, channel)
			} else {
				slog.Error("ticket close incomplete", "guild", guild, "ticket", channel, "step", err.Error())
			}
		}
		if h.lifecycle.Err() == nil && interaction != nil {
			message := "บันทึกบทสนทนาและปิดคำขอแล้ว ห้องเดิมยังอยู่"
			if err != nil {
				message = "ยังปิดคำขอไม่ได้ ห้องเดิมยังอยู่ กรุณาแจ้งผู้ดูแลให้ตรวจการเก็บประวัติ"
			}
			if errors.Is(err, errTranscriptLimit) {
				message = "ประวัติ Ticket เกินขนาดที่ระบบบันทึกได้ ห้องต้นฉบับยังอยู่ กรุณาแจ้งผู้ดูแล"
			}
			noticeCtx, stop := context.WithTimeout(h.lifecycle, 5*time.Second)
			defer stop()
			_, _ = s.FollowupMessageCreate(interaction, true, &discordgo.WebhookParams{Content: message, Flags: discordgo.MessageFlagsEphemeral}, discordgo.WithContext(noticeCtx))
		}
	}()
	return true
}

func (h *handler) recordArchiveReview(ctx context.Context, s *discordgo.Session, guild, channel string) {
	noticeCtx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	h.adminLog(noticeCtx, s, guild, channel, adminLogRecoveryNeedsReview)
}

func (h *handler) acquireArchiveSlot(ctx context.Context, wait bool) func() {
	h.archiveSlotsOnce.Do(func() { h.archiveSlots = make(chan struct{}, 2) })
	if wait {
		select {
		case h.archiveSlots <- struct{}{}:
		case <-ctx.Done():
			return nil
		}
	} else {
		select {
		case h.archiveSlots <- struct{}{}:
		default:
			return nil
		}
	}
	return func() { <-h.archiveSlots }
}

func unknownChannel(err error) bool {
	var rest *discordgo.RESTError
	return errors.As(err, &rest) && rest.Response != nil && rest.Response.StatusCode == http.StatusNotFound && rest.Message != nil && rest.Message.Code == 10003
}

// Only return operation names here. Never include Discord payloads or the close reason in logs.
func (h *handler) closeTicket(ctx context.Context, s *discordgo.Session, req closeRequest, recovering bool) error {
	guild, channel := req.guild, req.channel
	t, err := h.Store.GetTicket(ctx, channel)
	if err != nil || t == nil || t.Guild != guild || (t.Status != "open" && (recovering || t.Status != "closed")) {
		return errors.New("lookup")
	}
	checkpoint, err := h.archiveCheckpoint(ctx, channel)
	if err != nil && !req.rebuild && (recovering || !errors.Is(err, errLegacyArchiveRevision)) {
		return err
	}
	if req.rebuild {
		checkpoint = archiveCheckpoint{}
	}
	if recovering && !checkpoint.archived {
		return errArchiveConflict
	}
	ch, err := s.Channel(channel, discordgo.WithContext(ctx))
	if err != nil || !ticketTextChannel(ch, channel, guild) || ch.NSFW {
		return errors.New("channel unavailable for transcript")
	}
	cfg, configErr := h.Store.GetTicketConfig(ctx, guild)
	if configErr != nil || (cfg.ArchivePolicy != "channel" && cfg.ArchivePolicy != "dm") {
		return errors.New("archive policy is not configured")
	}
	permitted, policyErr := h.Store.ArchivePolicyAllowed(ctx, guild, cfg.ArchivePolicy)
	if policyErr != nil || !permitted || !h.Config.HasMessageContent() || !h.Store.IsModuleEnabled(ctx, guild, "tickets") {
		return errors.New("message content intent")
	}
	if !h.liveTicketCloser(ctx, s, t, req.closer, t.Status == "closed") {
		return errTicketCloserRevoked
	}
	allowed, err := featureutil.BotHasChannelPermissions(ctx, s, guild, h.BotID, ch, discordgo.PermissionViewChannel|discordgo.PermissionReadMessageHistory)
	if err != nil || !allowed {
		return errors.New("read permissions")
	}
	messages, newest, err := readTranscript(ctx, s, channel)
	if err != nil {
		if errors.Is(err, errTranscriptLimit) {
			return errTranscriptLimit
		}
		return errors.New("read transcript")
	}
	current := transcriptDigest(messages)
	target, dmOnly, err := h.destination(ctx, s, t)
	if err != nil {
		return err
	}
	if recovering && !checkpoint.completeFor(current, newest, target) {
		return errArchiveConflict
	}
	if !recovering {
		renderCloser, renderReason := req.closer, req.reason
		if t.Status == "closed" && !req.rebuild && !checkpoint.archived && strings.HasPrefix(checkpoint.digest, current+":partial:") && checkpoint.destination == target && checkpoint.latest == newest {
			renderCloser, renderReason = checkpoint.closer, checkpoint.reason
		}
		parts, err := splitTranscriptMessages(guild, channel, t.TicketNum, t.OwnerID, renderCloser, renderReason, messages)
		if err != nil {
			if errors.Is(err, errTranscriptLimit) {
				return errTranscriptLimit
			}
			return errors.New("render transcript")
		}
		// Resume a partial upload only if the rendered part boundaries still match.
		hash := sha256.New()
		for _, part := range parts {
			hash.Write(part)
		}
		partial := fmt.Sprintf("%s:partial:%x", current, hash.Sum(nil))
		if req.rebuild {
			hash.Write([]byte(req.rebuildID))
			partial = fmt.Sprintf("%s:partial:%x", current, hash.Sum(nil))
		}
		expected := partial
		if checkpoint.archived {
			expected = current
		}
		resumePartial := strings.HasPrefix(checkpoint.digest, current+":partial:") && checkpoint.destination == target && newest == checkpoint.latest && renderCloser == checkpoint.closer && renderReason == checkpoint.reason && !req.rebuild
		if resumePartial {
			partial = checkpoint.digest
			expected = partial
		}
		if expected != checkpoint.digest || target != checkpoint.destination || newest != checkpoint.latest || renderCloser != checkpoint.closer || renderReason != checkpoint.reason {
			checkpoint = archiveCheckpoint{}
			_, err = h.Store.SQL().ExecContext(ctx, `INSERT OR REPLACE INTO ticket_archives(channel_id,digest,destination,latest_id,closer,reason,parts) VALUES(?,?,?,?,?,?,?)`, channel, partial, target, newest, renderCloser, renderReason, len(parts))
			if err != nil {
				return errors.New("prepare checkpoint")
			}
		}
		if checkpoint.parts != 0 && checkpoint.parts != len(parts) {
			return errArchiveConflict
		}
		if checkpoint.sent > 0 {
			receiptsMatch, receiptErr := h.archivePartsReceipted(ctx, t, target, partial, parts, checkpoint.sent)
			if receiptErr != nil {
				return receiptErr
			}
			if !receiptsMatch {
				return errArchiveConflict
			}
		}
		for i := checkpoint.sent; !checkpoint.archived && i < len(parts); i++ {
			if !h.liveTicketCloser(ctx, s, t, req.closer, t.Status == "closed") {
				return errTicketCloserRevoked
			}
			if err := h.sendArchivePart(ctx, s, t, target, partial, dmOnly, parts, i); err != nil {
				return err
			}
			_, err = h.Store.SQL().ExecContext(ctx, `UPDATE ticket_archives SET sent=?, archived=(parts=?), digest=CASE WHEN parts=? THEN ? ELSE digest END WHERE channel_id=?`, i+1, i+1, i+1, current, channel)
			if err != nil {
				return errors.New("save checkpoint")
			}
		}
		config, configErr := h.Store.GetTicketConfig(ctx, guild)
		if configErr == nil && config.SendOwnerCopy && !dmOnly && !checkpoint.archived && h.liveTicketCloser(ctx, s, t, req.closer, t.Status == "closed") {
			if err := h.sendCopy(ctx, s, t, partial, parts); err != nil {
				slog.Warn("ticket DM unavailable, archive delivered", "ticket", channel, "guild", guild)
			}
		}
	}
	verified, lastID, err := readTranscript(ctx, s, channel)
	if err != nil {
		return errors.New("verify transcript")
	}
	if lastID != newest || transcriptDigest(verified) != current {
		return errArchiveConflict
	}
	finalTarget, _, err := h.destination(ctx, s, t)
	if err != nil || finalTarget != target {
		return errArchiveConflict
	}
	if err := verifyLatestMessage(ctx, s, channel, newest); err != nil {
		return err
	}
	if !h.liveTicketCloser(ctx, s, t, req.closer, t.Status == "closed") {
		return errTicketCloserRevoked
	}
	confirmed, err := h.archiveCheckpoint(ctx, channel)
	if err != nil {
		return err
	}
	if !confirmed.completeFor(current, newest, target) {
		return errArchiveConflict
	}
	if err := h.markClosed(ctx, channel); err != nil {
		return err
	}
	if incident, err := h.Store.TicketRecoveryIncident(ctx, channel); err == nil && incident != nil {
		h.adminLog(ctx, s, guild, channel, adminLogRecoveryCompleted)
	}
	h.lifecycleLog(ctx, s, guild, fmt.Sprintf("Ticket #%04d closed · channel %s", t.TicketNum, channel))
	return nil
}

func verifyLatestMessage(ctx context.Context, s *discordgo.Session, channel, newest string) error {
	last, err := s.ChannelMessages(channel, 1, "", "", "", discordgo.WithContext(ctx))
	if err != nil || (len(last) == 0 && newest != "") || (len(last) > 0 && (last[0] == nil || last[0].ID != newest)) {
		return errors.New("verify latest message")
	}
	return nil
}

func (h *handler) markClosed(ctx context.Context, channel string) error {
	if err := h.Store.CloseTicket(ctx, channel); err != nil {
		return errors.New("record closure")
	}
	return nil
}

func (h *handler) destination(ctx context.Context, s *discordgo.Session, t *storage.TicketInfo) (string, bool, error) {
	cfg, err := h.Store.GetTicketConfig(ctx, t.Guild)
	if err != nil {
		return "", false, errors.New("read destination")
	}
	if allowed, err := h.Store.ArchivePolicyAllowed(ctx, t.Guild, cfg.ArchivePolicy); err != nil || !allowed {
		return "", false, errors.New("archive destination restricted by owner")
	}
	if cfg.ArchivePolicy == "channel" {
		target := cfg.TranscriptChannelID
		if target == "" {
			return "", false, errors.New("transcript destination required")
		}
		if h.archiveChannelAllowed(ctx, s, t, target) {
			return target, false, nil
		}
		return "", false, errors.New("transcript destination is not private")
	}
	if cfg.ArchivePolicy != "dm" {
		return "", false, errors.New("transcript destination required")
	}
	dm, err := s.UserChannelCreate(t.OwnerID, discordgo.WithContext(ctx))
	if err != nil || dm == nil || dm.ID == "" {
		return "", false, errors.New("open DM")
	}
	return dm.ID, true, nil
}

func (h *handler) sendCopy(ctx context.Context, s *discordgo.Session, t *storage.TicketInfo, revision string, parts [][]byte) error {
	dm, err := s.UserChannelCreate(t.OwnerID, discordgo.WithContext(ctx))
	if err != nil || dm == nil || dm.ID == "" {
		return errors.New("open DM")
	}
	for i := range parts {
		if err := h.sendArchivePart(ctx, s, t, dm.ID, revision, true, parts, i); err != nil {
			return err
		}
	}
	return nil
}

// This path is exclusive to a fresh, explicit no-archive confirmation.
// Recovery and legacy confirmations must never fall back to deleting a room.
func (h *handler) deleteWithoutArchive(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, token string) error {
	if !h.consumeNoArchiveConfirmation(i, token) {
		return errors.New("invalid or expired no archive confirmation")
	}
	if _, busy := h.active.LoadOrStore(i.ChannelID, true); busy {
		return errors.New("close in progress")
	}
	defer h.active.Delete(i.ChannelID)
	if denial, err := h.checkCloser(ctx, s, i); err != nil || denial != "" {
		return errors.New("not authorized")
	}
	ch, err := s.Channel(i.ChannelID, discordgo.WithContext(ctx))
	if err != nil || ch == nil || ch.ID != i.ChannelID || ch.GuildID != i.GuildID {
		return errors.New("channel")
	}
	cfg, err := h.Store.GetTicketConfig(ctx, i.GuildID)
	if err != nil || cfg.ArchivePolicy != "no_archive" || !h.Store.IsModuleEnabled(ctx, i.GuildID, "tickets") {
		return errors.New("no archive not authorized")
	}
	allowed, err := h.Store.ArchivePolicyAllowed(ctx, i.GuildID, "no_archive")
	if err != nil || !allowed {
		return errors.New("no archive restricted by owner")
	}
	ticket, err := h.Store.GetTicket(ctx, i.ChannelID)
	if err != nil || ticket == nil || ticket.Guild != i.GuildID || ticket.Status != "open" || !h.liveTicketCloser(ctx, s, ticket, i.Member.User.ID, false) {
		return errTicketCloserRevoked
	}
	if _, err := h.Store.SQL().ExecContext(ctx, "INSERT OR IGNORE INTO ticket_delete_intents(channel_id,guild) VALUES(?,?)", i.ChannelID, i.GuildID); err != nil {
		return errors.New("record ticket delete intent")
	}
	if _, err := s.ChannelDelete(i.ChannelID, discordgo.WithContext(ctx)); err != nil && !unknownChannel(err) {
		return errors.New("delete channel")
	}
	return h.markClosed(ctx, i.ChannelID)
}
