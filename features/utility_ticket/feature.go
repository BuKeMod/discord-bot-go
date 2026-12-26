package utility_ticket

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
)

type handler struct {
	feature.Dependencies
	active                 sync.Map
	creating               sync.Map
	configuring            sync.Map
	adminLogNotices        sync.Map
	workers                sync.WaitGroup
	noArchiveConfirmations sync.Map
	rebuildConfirmations   sync.Map
	lifecycle              context.Context
	archiveSlotsOnce       sync.Once
	archiveSlots           chan struct{}
}

type noArchiveConfirmation struct {
	guild, channel, actor string
	expires               time.Time
}

type rebuildConfirmation struct {
	guild, channel, actor         string
	checkpoint                    archiveCheckpoint
	revision, latest, destination string
	expires                       time.Time
}

func (h *handler) issueNoArchiveConfirmation(i *discordgo.InteractionCreate) string {
	if i == nil || i.Member == nil || i.Member.User == nil || i.GuildID == "" || i.ChannelID == "" {
		return ""
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return ""
	}
	token := hex.EncodeToString(nonce[:])
	now := time.Now()
	h.noArchiveConfirmations.Range(func(key, value any) bool {
		if pending, ok := value.(noArchiveConfirmation); ok && now.After(pending.expires) {
			h.noArchiveConfirmations.Delete(key)
		}
		return true
	})
	h.noArchiveConfirmations.Store(token, noArchiveConfirmation{guild: i.GuildID, channel: i.ChannelID, actor: i.Member.User.ID, expires: now.Add(2 * time.Minute)})
	return token
}

func (h *handler) consumeNoArchiveConfirmation(i *discordgo.InteractionCreate, token string) bool {
	if token == "" || i == nil || i.Member == nil || i.Member.User == nil {
		return false
	}
	value, ok := h.noArchiveConfirmations.LoadAndDelete(token)
	if !ok {
		return false
	}
	pending, ok := value.(noArchiveConfirmation)
	return ok && time.Now().Before(pending.expires) && pending.guild == i.GuildID && pending.channel == i.ChannelID && pending.actor == i.Member.User.ID
}

func New(d feature.Dependencies) feature.Module {
	h := &handler{Dependencies: d}
	var intents discordgo.Intent
	if d.Config.HasMessageContent() {
		intents = discordgo.IntentsMessageContent
	}
	adminPerm := int64(discordgo.PermissionAdministrator)

	return feature.Module{
		Name: "Utility_ticket", Group: "tickets",
		Descriptor: feature.Descriptor{ID: "ticket", Name: "รับเรื่องจากสมาชิก", Description: "เปิดห้องส่วนตัวและจัดเก็บบทสนทนา", Category: "Support", Keywords: []string{"tickets", "ticket", "panel", "transcript", "support"}},
		Settings:   h, Health: h,
		Intents: intents,
		Start:   h.start,
		Stop:    h.workers.Wait,
		Commands: []feature.Command{
			{
				Definition: &discordgo.ApplicationCommand{
					Name:                     "ticket",
					Description:              "จัดการคำขอความช่วยเหลือจากสมาชิก",
					DefaultMemberPermissions: &adminPerm,
					Options: []*discordgo.ApplicationCommandOption{
						feature.Action("panel", "close", "delete_archived"),
						{
							Type:         discordgo.ApplicationCommandOptionChannel,
							Name:         "channel",
							Description:  "ห้องที่ต้องการวางปุ่มขอความช่วยเหลือ",
							Required:     false,
							ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText},
						},
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "title",
							Description: "หัวข้อบนข้อความรับเรื่อง",
							Required:    false,
							MaxLength:   150,
						},
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "description",
							Description: "คำอธิบายบนข้อความรับเรื่อง",
							Required:    false,
							MaxLength:   1000,
						},
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "button_text",
							Description: "ข้อความบนปุ่มสร้างคำขอ",
							Required:    false,
							MaxLength:   80,
						},
						{
							Type:         discordgo.ApplicationCommandOptionChannel,
							Name:         "category",
							Description:  "หมวดหมู่สำหรับห้องคำขอ",
							Required:     false,
							ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildCategory},
						},
						{
							Type:        discordgo.ApplicationCommandOptionRole,
							Name:        "support_role",
							Description: "ยศทีมงานที่มองเห็นห้องคำขอ",
							Required:    false,
						},
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "reason",
							Description: "เหตุผลในการปิดคำขอ",
							Required:    false,
							MaxLength:   300,
						},
					},
				},
				Execute: h.executeCommand,
			},
		},
		ComponentPrefix:  "ticket_",
		ComponentHandler: h.handleComponent,
	}
}

func (h *handler) executeCommand(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	action := featureutil.String(i, "action", "panel")

	switch action {
	case "panel":
		if _, busy := h.configuring.LoadOrStore(i.GuildID, true); busy {
			return "กำลังตั้งค่ารับเรื่อง กรุณารอสักครู่", nil
		}
		defer h.configuring.Delete(i.GuildID)
		stored, err := h.Store.GetTicketConfig(ctx, i.GuildID)
		if err != nil {
			return "", err
		}
		chID := stored.PanelChannelID
		if featureutil.Option(i, "channel") != nil {
			chID = featureutil.String(i, "channel", "")
		}
		if chID == "" {
			chID = i.ChannelID
		}
		panelChannel, err := s.Channel(chID, discordgo.WithContext(ctx))
		if err != nil || !ticketTextChannel(panelChannel, chID, i.GuildID) {
			return "กรุณาเลือกห้องข้อความในเซิร์ฟเวอร์นี้สำหรับวางปุ่มรับเรื่อง", nil
		}
		if chID == stored.TranscriptChannelID {
			return "ห้องรับเรื่อง ต้องไม่ใช่ห้องเก็บประวัติ", nil
		}
		title := featureutil.String(i, "title", "ศูนย์ช่วยเหลือ")
		desc := featureutil.String(i, "description", "เปิดห้องส่วนตัวเพื่อคุยกับผู้ดูแลและทีมช่วยเหลือ")
		btnText := featureutil.String(i, "button_text", "ขอความช่วยเหลือ")
		category := featureutil.String(i, "category", "")
		supportRole := featureutil.String(i, "support_role", "")

		if supportRole == i.GuildID {
			return "เลือกยศทีมงานที่จำกัดผู้เข้าถึงแทน @everyone เพื่อให้ห้องคำขอเป็นส่วนตัว", nil
		}
		stored.PanelChannelID = chID
		if supportRole != "" {
			stored.SupportRoleID = supportRole
		}
		if category != "" {
			stored.CategoryID = category
		}
		remove, issue := h.closeReadiness(ctx, s, i.GuildID, stored, "")
		if issue == "" {
			issue = h.openIssue(ctx, s, i.GuildID, stored)
		}
		if issue == "" {
			issue = h.panelIssue(ctx, s, i.GuildID, chID, false)
		}
		if issue != "" {
			msg, rows := blocked(i, issue)
			feature.SetComponents(ctx, rows)
			return "ยังส่งปุ่มไม่ได้ · " + msg, nil
		}
		if err := h.Store.UpdateTicketPanelConfig(ctx, i.GuildID, category, supportRole, chID); err != nil {
			return "", err
		}

		embed := &discordgo.MessageEmbed{
			Title:       title,
			Description: desc,
			Color:       0x5865F2, // Blurple
			Footer: &discordgo.MessageEmbedFooter{
				Text: panelNotice(remove),
			},
		}

		button := discordgo.Button{
			Label:    btnText,
			Style:    discordgo.PrimaryButton,
			CustomID: "ticket_create",
			Emoji: &discordgo.ComponentEmoji{
				Name: "📩",
			},
		}

		_, err = s.ChannelMessageSendComplex(chID, &discordgo.MessageSend{
			Embeds: []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{button},
				},
			},
		})
		if err != nil {
			return "", fmt.Errorf("ไม่สามารถวางปุ่มรับเรื่อง ในห้องนั้นได้: %w", err)
		}

		result := fmt.Sprintf("วางปุ่มขอความช่วยเหลือใน <#%s> แล้ว", chID)
		if remove {
			result += "\nการปิดจะลบห้องโดยไม่เก็บประวัติ"
		}
		return result, nil

	case "close":
		reason := featureutil.String(i, "reason", "ไม่ระบุเหตุผล")
		return h.startTicketClose(ctx, s, i, reason)
	case "delete_archived":
		return h.prepareArchiveDeletion(ctx, i)

	default:
		return "กรุณาเลือกการทำงานอีกครั้ง", nil
	}
}

func (h *handler) handleComponent(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (bool, error) {
	customID := i.MessageComponentData().CustomID
	if channel, ok := strings.CutPrefix(customID, "ticket_recovery_review:"); ok {
		return true, h.reviewRecoveryIncident(ctx, s, i, channel)
	}
	if token, ok := strings.CutPrefix(customID, "ticket_rebuild_confirm:"); ok {
		if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}); err != nil {
			return true, err
		}
		err := h.confirmArchiveRebuild(ctx, s, i, token)
		message := "กำลังสร้างประวัติชุดใหม่ ระบบจะเก็บห้องและไฟล์เดิมไว้"
		if err != nil {
			message = "ยืนยันสร้างประวัติใหม่ไม่ได้ กรุณาตรวจสถานะ Ticket และเริ่มตรวจใหม่"
		}
		_, editErr := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &message, Components: &[]discordgo.MessageComponent{}, Embeds: &[]*discordgo.MessageEmbed{}})
		return true, editErr
	}
	if token, ok := strings.CutPrefix(customID, "ticket_close_no_archive:"); ok {
		if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}); err != nil {
			return true, err
		}
		if err := h.deleteWithoutArchive(ctx, s, i, token); err != nil {
			msg := "ยืนยันลบห้องไม่สำเร็จ กรุณาเริ่มคำขอปิดใหม่และตรวจนโยบายอีกครั้ง"
			_, err = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &msg, Components: &[]discordgo.MessageComponent{}, Embeds: &[]*discordgo.MessageEmbed{}})
			return true, err
		}
		return true, nil
	}
	if digest, ok := strings.CutPrefix(customID, "ticket_delete_archived:"); ok {
		if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}); err != nil {
			return true, err
		}
		if err := h.deleteArchivedTicket(ctx, s, i, digest); err != nil {
			msg := "ลบห้องไม่ได้ โปรดตรวจสิทธิ์และประวัติ หากข้อความเปลี่ยนให้ผู้ดูแลใช้ /ticket action:close เพื่อบันทึกประวัติใหม่ก่อนยืนยันลบ"
			_, err = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &msg, Components: &[]discordgo.MessageComponent{}})
			return true, err
		}
		return true, nil
	}

	// Acknowledge before any channel or permissions lookup.
	if customID == "ticket_create" || customID == "ticket_close" {
		if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral}}); err != nil {
			return true, err
		}
	}
	switch customID {
	case "ticket_create":
		h.createTicket(ctx, s, i)
		return true, nil

	case "ticket_close":
		if denial, err := h.checkCloser(ctx, s, i); err != nil || denial != "" {
			if err != nil {
				denial = "ตรวจสอบคำขอไม่สำเร็จ โปรดลองอีกครั้ง"
			}
			ticketCreateFailure(s, i, denial)
			return true, nil
		}
		remove, issue := h.checkClose(ctx, s, i)
		if issue != "" {
			msg, rows := blocked(i, issue)
			return true, ticketResult(s, i, "ยังปิดคำขอไม่ได้", msg, rows...)
		}
		confirmID := "ticket_close_confirm"
		description := "ระบบจะเก็บห้องไว้หลังบันทึกประวัติ ยืนยันปิดคำขอนี้หรือไม่?"
		if remove {
			token := h.issueNoArchiveConfirmation(i)
			if token == "" {
				return true, ticketResult(s, i, "ยืนยันการปิดคำขอ", "สร้างคำยืนยันไม่ได้ กรุณาลองอีกครั้ง")
			}
			confirmID = "ticket_close_no_archive:" + token
			description = "ห้องนี้จะถูกลบถาวรโดยไม่บันทึกประวัติ ยืนยันลบห้องหรือไม่?"
		}
		label := "ยืนยันปิดคำขอ"
		if remove {
			label = "ยืนยันลบห้องถาวร"
		}
		return true, ticketResult(s, i, "ยืนยันการปิดคำขอ", description, featureutil.Row(discordgo.Button{Style: discordgo.DangerButton, Label: label, CustomID: confirmID}, featureutil.Button("ticket_close_cancel", "ยกเลิก")))

	case "ticket_close_cancel":
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{
				Embeds: []*discordgo.MessageEmbed{
					{
						Title:       "↩️ ยกเลิกการปิดคำขอ",
						Description: "ยกเลิกการปิดคำขอแล้ว คุณสามารถสนทนาต่อได้ตามปกติครับ",
						Color:       0x5865F2,
					},
				},
				Components: []discordgo.MessageComponent{},
			},
		})
		return true, nil

	case "ticket_close_confirm":
		if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}); err != nil {
			return true, err
		}
		ctx, out := feature.ContextWithResponse(ctx)
		message, err := h.startTicketClose(ctx, s, i, "ปิดโดยผู้ใช้")
		if err != nil {
			message = "ตรวจสอบคำขอไม่สำเร็จ โปรดลองอีกครั้ง"
		}
		if out.Embed != nil {
			return true, ticketResult(s, i, out.Embed.Title, out.Embed.Description, out.Components...)
		}
		return true, ticketResult(s, i, "สถานะคำขอ", message)
	}
	return false, nil
}

func (h *handler) createTicket(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	guildID := i.GuildID
	userID := i.Member.User.ID

	// Serialize repeated clicks until the new channel is recorded in SQLite.
	key := [2]string{guildID, userID}
	if _, busy := h.creating.LoadOrStore(key, true); busy {
		ticketCreateFailure(s, i, "กำลังเปิดคำขอของคุณ กรุณารอสักครู่")
		return
	}
	defer h.creating.Delete(key)
	// Check if user already has an open ticket
	existingCh, err := h.Store.GetActiveTicket(ctx, guildID, userID)
	if err != nil {
		ticketCreateFailure(s, i, "ตรวจสอบคำขอเดิมไม่ได้ กรุณาลองอีกครั้ง")
		return
	}
	opening, err := h.findTicketOpening(ctx, guildID, userID)
	if err != nil {
		ticketCreateFailure(s, i, "ตรวจสอบงานเปิดคำขอไม่สำเร็จ กรุณาลองอีกครั้ง")
		return
	}
	if existingCh != "" {
		ch, lookupErr := s.Channel(existingCh, discordgo.WithContext(ctx))
		if unknownChannel(lookupErr) {
			if err := h.markClosed(ctx, existingCh); err != nil {
				ticketCreateFailure(s, i, "อัปเดตสถานะคำขอเดิมไม่สำเร็จ กรุณาลองอีกครั้ง")
				return
			}
			existingCh = ""
			if opening != nil {
				if err := h.discardTicketOpening(ctx, guildID, userID, opening); err != nil {
					ticketCreateFailure(s, i, "อัปเดตสถานะคำขอเดิมไม่สำเร็จ กรุณาลองอีกครั้ง")
					return
				}
				opening = nil
			}
		} else if lookupErr != nil || !ticketTextChannel(ch, existingCh, guildID) {
			ticketCreateFailure(s, i, "ตรวจสอบห้องคำขอเดิมไม่ได้ กรุณาลองอีกครั้ง")
			return
		}
	}
	if existingCh != "" && opening == nil {
		_ = ticketResult(s, i, "คุณมีคำขอที่ยังเปิดอยู่", "สนทนาต่อได้ที่ "+featureutil.ChannelLabel(existingCh))
		return
	}

	cfg, err := h.Store.GetTicketConfig(ctx, guildID)
	if err != nil {
		ticketCreateFailure(s, i, "อ่านการตั้งค่ารับเรื่องไม่สำเร็จ กรุณาลองอีกครั้ง")
		return
	}
	if cfg.SupportRole == guildID {
		ticketCreateFailure(s, i, "ให้ผู้ดูแลเปลี่ยนยศทีมงานจาก @everyone ก่อนเปิดคำขอ")
		return
	}
	if opening == nil {
		if _, issue := h.closeReadiness(ctx, s, guildID, cfg, ""); issue != "" {
			msg, rows := blocked(i, issue)
			_ = ticketResult(s, i, "ยังเปิดคำขอไม่ได้", msg, rows...)
			return
		}
		if cfg.PanelChannelID == "" {
			ticketCreateFailure(s, i, "จุดรับเรื่องนี้ถูกปิดแล้ว กรุณาแจ้งผู้ดูแล")
			return
		}
		if cfg.PanelChannelID != i.ChannelID {
			ticketCreateFailure(s, i, "ย้ายจุดรับเรื่องแล้ว กรุณาใช้ "+featureutil.ChannelLabel(cfg.PanelChannelID))
			return
		}
		if issue := h.openIssue(ctx, s, guildID, cfg); issue != "" {
			msg, rows := blocked(i, issue)
			_ = ticketResult(s, i, "ยังเปิดคำขอไม่ได้", msg, rows...)
			return
		}
		opening, err = h.reserveTicketOpening(ctx, guildID, userID)
		if err != nil {
			ticketCreateFailure(s, i, "ออกเลขคำขอ ไม่สำเร็จ กรุณาลองอีกครั้ง")
			return
		}
	}
	if existingCh != "" {
		h.finishOpening(ctx, s, i, existingCh, opening, cfg.SupportRole)
		return
	}
	ticketNum := opening.number

	channelName := fmt.Sprintf("ticket-%04d", ticketNum)

	// Overwrites
	overwrites := []*discordgo.PermissionOverwrite{
		{
			ID:   guildID, // @everyone
			Type: discordgo.PermissionOverwriteTypeRole,
			Deny: discordgo.PermissionViewChannel,
		},
		{
			ID:    userID,
			Type:  discordgo.PermissionOverwriteTypeMember,
			Allow: discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionAttachFiles | discordgo.PermissionEmbedLinks | discordgo.PermissionReadMessageHistory,
		},
		{
			ID:    h.BotID,
			Type:  discordgo.PermissionOverwriteTypeMember,
			Allow: discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks | discordgo.PermissionReadMessageHistory | discordgo.PermissionManageChannels,
		},
	}

	if cfg.SupportRole != "" {
		overwrites = append(overwrites, &discordgo.PermissionOverwrite{
			ID:    cfg.SupportRole,
			Type:  discordgo.PermissionOverwriteTypeRole,
			Allow: discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionAttachFiles | discordgo.PermissionEmbedLinks | discordgo.PermissionReadMessageHistory,
		})
	}

	data := discordgo.GuildChannelCreateData{
		Name:                 channelName,
		Type:                 discordgo.ChannelTypeGuildText,
		ParentID:             cfg.Category,
		PermissionOverwrites: overwrites,
	}

	ch, err := h.provisionTicketRoom(ctx, s, guildID, userID, opening, data)
	if err != nil {
		ticketCreateFailure(s, i, "เปิดห้องไม่ได้ กรุณาให้ผู้ดูแลตรวจสิทธิ์สร้างห้องของบอต")
		return
	}

	if err := h.Store.CreateTicket(ctx, ch.ID, guildID, userID, ticketNum, opening.created); err != nil {
		ticketCreateFailure(s, i, fmt.Sprintf("สร้างห้อง <#%s> แล้ว แต่บันทึกคำขอ ไม่สำเร็จ กรุณากดเปิดคำขออีกครั้งเพื่อใช้ห้องเดิม", ch.ID))
		return
	}
	h.finishOpening(ctx, s, i, ch.ID, opening, cfg.SupportRole)
}

func (h *handler) finishOpening(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, channel string, opening *ticketOpening, supportRole string) {
	userID := i.Member.User.ID
	if opening.welcomeStarted {
		found, err := h.ticketWelcomeFound(ctx, s, channel)
		if err != nil {
			ticketCreateFailure(s, i, "ตรวจสอบปุ่มปิดคำขอไม่สำเร็จ กรุณาลองอีกครั้ง")
			return
		}
		if found {
			h.completeOpening(ctx, s, i, channel, opening)
			return
		}
	}
	if _, err := h.Store.SQL().ExecContext(ctx, `UPDATE ticket_openings SET welcome_started=1 WHERE guild=? AND owner_id=? AND ticket_num=?`, i.GuildID, userID, opening.number); err != nil {
		ticketCreateFailure(s, i, "บันทึกสถานะปุ่มปิดคำขอไม่สำเร็จ กรุณาลองอีกครั้ง")
		return
	}
	// Send initial message in ticket channel
	mentionText := fmt.Sprintf("<@%s>", userID)
	if supportRole != "" {
		mentionText += fmt.Sprintf(" <@&%s>", supportRole)
	}

	ticketEmbed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🎫 คำขอ #%04d", opening.number),
		Description: fmt.Sprintf("สวัสดี <@%s> ขอบคุณที่ติดต่อเรา กรุณาแจ้งรายละเอียดหรือคำถามที่คุณต้องการความช่วยเหลือ ทีมงานจะเข้ามาตอบกลับโดยเร็วที่สุดครับ", userID),
		Color:       0x5865F2,
		Fields: []*discordgo.MessageEmbedField{
			{Name: "ผู้เปิดคำขอ", Value: fmt.Sprintf("<@%s>", userID), Inline: true},
			{Name: "เวลาที่เปิด", Value: fmt.Sprintf("<t:%d:F>", opening.created), Inline: true},
		},
	}

	closeBtn := discordgo.Button{
		Label:    "🔒 ปิดคำขอ",
		Style:    discordgo.DangerButton,
		CustomID: "ticket_close",
	}

	msg, err := s.ChannelMessageSendComplex(channel, &discordgo.MessageSend{
		Content:         mentionText,
		AllowedMentions: &discordgo.MessageAllowedMentions{Users: []string{userID}, Roles: allowedSupportRoles(supportRole)},
		Embeds:          []*discordgo.MessageEmbed{ticketEmbed},
		Components: []discordgo.MessageComponent{
			discordgo.ActionsRow{
				Components: []discordgo.MessageComponent{closeBtn},
			},
		},
	}, discordgo.WithContext(ctx), discordgo.WithRestRetries(0))
	if err != nil || msg == nil || msg.ID == "" {
		ticketCreateFailure(s, i, fmt.Sprintf("เปิดคำขอที่ <#%s> แล้ว แต่ส่งปุ่มปิดไม่ได้ กรุณากดเปิดคำขออีกครั้ง", channel))
		return
	}
	h.completeOpening(ctx, s, i, channel, opening)
}

func (h *handler) completeOpening(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, channel string, opening *ticketOpening) {
	if err := h.discardTicketOpening(ctx, i.GuildID, i.Member.User.ID, opening); err != nil {
		ticketCreateFailure(s, i, fmt.Sprintf("เปิดคำขอที่ <#%s> แล้ว แต่บันทึกสถานะปุ่มปิดไม่ได้", channel))
		return
	}
	_ = ticketResult(s, i, "เปิดคำขอแล้ว", "พิมพ์รายละเอียดใน "+featureutil.ChannelLabel(channel))
	h.lifecycleLog(ctx, s, i.GuildID, fmt.Sprintf("Ticket #%04d opened · channel %s", opening.number, channel))
}

func ticketCreateFailure(s *discordgo.Session, i *discordgo.InteractionCreate, message string) {
	_ = ticketResult(s, i, "ทำรายการไม่สำเร็จ", message)
}
func ticketResult(s *discordgo.Session, i *discordgo.InteractionCreate, title, desc string, rows ...discordgo.MessageComponent) error {
	if rows == nil {
		rows = []discordgo.MessageComponent{}
	}
	_, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Embeds: &[]*discordgo.MessageEmbed{{Title: title, Description: desc, Color: 0x5865F2}}, Components: &rows, AllowedMentions: &discordgo.MessageAllowedMentions{}})
	return err
}

func allowedSupportRoles(id string) []string {
	if id == "" {
		return nil
	}
	return []string{id}
}

func panelNotice(remove bool) string {
	if remove {
		return "ผู้ดูแลและทีมที่ได้รับสิทธิ์เห็นห้องนี้ เมื่อปิดจะลบห้องโดยไม่บันทึกประวัติ"
	}
	return "ผู้ดูแลและทีมที่ได้รับสิทธิ์เห็นห้องนี้ เมื่อปิดจะบันทึกบทสนทนาและเก็บห้องไว้"
}
