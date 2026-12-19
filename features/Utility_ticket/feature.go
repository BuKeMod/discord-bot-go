package utility_ticket

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
)

type handler struct {
	feature.Dependencies
	active           sync.Map
	creating         sync.Map
	workers          sync.WaitGroup
	lifecycle        context.Context
	archiveSlotsOnce sync.Once
	archiveSlots     chan struct{}
}

func New(d feature.Dependencies) feature.Module {
	h := &handler{Dependencies: d}
	var intents discordgo.Intent
	if d.Config.TicketTranscriptsEnabled || d.Config.MessageLogsEnabled {
		intents = discordgo.IntentsMessageContent
	}
	adminPerm := int64(discordgo.PermissionAdministrator)

	return feature.Module{
		Name: "Utility_ticket", Group: "tickets",
		Intents: intents,
		Start:   h.start,
		Stop:    h.workers.Wait,
		Commands: []feature.Command{
			{
				Definition: &discordgo.ApplicationCommand{
					Name:                     "ticket",
					Description:              "ระบบ Ticket สำหรับเปิดห้องช่วยเหลือสมาชิก",
					DefaultMemberPermissions: &adminPerm,
					Options: []*discordgo.ApplicationCommandOption{
						feature.Action("panel", "close", "delete_archived"),
						{
							Type:         discordgo.ApplicationCommandOptionChannel,
							Name:         "channel",
							Description:  "ห้องที่ต้องการส่ง Panel สร้าง Ticket (ใช้กับ panel)",
							Required:     false,
							ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText},
						},
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "title",
							Description: "หัวข้อบน Ticket Panel",
							Required:    false,
							MaxLength:   150,
						},
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "description",
							Description: "คำอธิบายบน Ticket Panel",
							Required:    false,
							MaxLength:   1000,
						},
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "button_text",
							Description: "ข้อความบนปุ่มสร้าง Ticket",
							Required:    false,
							MaxLength:   80,
						},
						{
							Type:         discordgo.ApplicationCommandOptionChannel,
							Name:         "category",
							Description:  "หมวดหมู่ (Category) ที่จะสร้างห้อง Ticket",
							Required:     false,
							ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildCategory},
						},
						{
							Type:        discordgo.ApplicationCommandOptionRole,
							Name:        "support_role",
							Description: "Role ของทีมงานที่สามารถมองเห็นห้อง Ticket",
							Required:    false,
						},
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "reason",
							Description: "เหตุผลในการปิด Ticket (ใช้กับ close)",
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
		chID := featureutil.String(i, "channel", i.ChannelID)
		title := featureutil.String(i, "title", "📩 ศูนย์บริการช่วยเหลือ (Support Tickets)")
		desc := featureutil.String(i, "description", "หากคุณมีคำถาม พบปัญหา หรือต้องการความช่วยเหลือจากทีมงาน\nกรุณากดปุ่ม **\"สร้าง Ticket\"** ด้านล่างนี้เพื่อเปิดห้องสนทนาส่วนตัวครับ")
		btnText := featureutil.String(i, "button_text", "📩 สร้าง Ticket (Create Ticket)")
		category := featureutil.String(i, "category", "")
		supportRole := featureutil.String(i, "support_role", "")

		if supportRole == i.GuildID {
			return "เลือกยศทีมงานที่จำกัดผู้เข้าถึงแทน @everyone เพื่อให้ห้อง Ticket เป็นส่วนตัว", nil
		}
		if err := h.Store.UpdateTicketPanelConfig(ctx, i.GuildID, category, supportRole); err != nil {
			return "", err
		}

		embed := &discordgo.MessageEmbed{
			Title:       title,
			Description: desc,
			Color:       0x5865F2, // Blurple
			Footer: &discordgo.MessageEmbedFooter{
				Text: "กดปุ่มด้านล่างเพื่อเปิดห้องสนทนาส่วนตัวกับทีมงาน",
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

		_, err := s.ChannelMessageSendComplex(chID, &discordgo.MessageSend{
			Embeds: []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{button},
				},
			},
		})
		if err != nil {
			return "", fmt.Errorf("ไม่สามารถส่ง Ticket Panel ในห้องนั้นได้: %w", err)
		}

		result := fmt.Sprintf("ส่ง Ticket Panel ในห้อง <#%s> แล้ว", chID)
		if h.Store.IsModuleEnabled(ctx, i.GuildID, "ticket_no_archive") {
			result += "\nเมื่อปิดห้อง ระบบจะไม่เก็บประวัติ"
		} else if !h.Config.TicketTranscriptsEnabled && !h.Config.MessageLogsEnabled {
			result += "\n⚠️ ก่อนปิด Ticket ต้องเปิด Message Content Intent แล้วเริ่มบอทใหม่ หรือเลือกปิดโดยไม่เก็บประวัติใน `/setup`"
		} else if !h.Store.IsModuleEnabled(ctx, i.GuildID, "ticket_transcripts") {
			result += "\n⚠️ เลือกนโยบายเก็บประวัติใน /setup ก่อนปิด Ticket"
		}
		return result, nil

	case "close":
		reason := featureutil.String(i, "reason", "ไม่ระบุเหตุผล")
		return h.startTicketClose(ctx, s, i, reason)
	case "delete_archived":
		return h.prepareArchiveDeletion(ctx, i)

	default:
		return "Action ไม่ถูกต้อง", nil
	}
}

func (h *handler) handleComponent(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (bool, error) {
	customID := i.MessageComponentData().CustomID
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

	switch customID {
	case "ticket_create":
		h.createTicket(ctx, s, i)
		return true, nil

	case "ticket_close":
		if denial, err := h.checkCloser(ctx, s, i); err != nil || denial != "" {
			if err != nil {
				denial = "ตรวจสอบ Ticket ไม่สำเร็จ โปรดลองอีกครั้ง"
			}
			ticketCreateFailure(s, i, denial)
			return true, nil
		}
		confirmID := "ticket_close_confirm"
		description := "ระบบจะเก็บห้องไว้หลังบันทึกประวัติ ยืนยันปิด Ticket นี้หรือไม่?"
		if h.Store.IsModuleEnabled(ctx, i.GuildID, "ticket_no_archive") {
			confirmID = "ticket_close_no_archive"
			description = "ห้องนี้จะถูกลบถาวรโดยไม่บันทึกประวัติ ยืนยันลบห้องหรือไม่?"
		}
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Embeds: []*discordgo.MessageEmbed{
					{
						Title:       "🔒 ยืนยันการปิด Ticket",
						Description: description,
						Color:       0xED4245,
					},
				},
				Flags: discordgo.MessageFlagsEphemeral,
				Components: []discordgo.MessageComponent{
					discordgo.ActionsRow{
						Components: []discordgo.MessageComponent{
							discordgo.Button{
								Label:    "ยืนยันปิด Ticket",
								Style:    discordgo.DangerButton,
								CustomID: confirmID,
								Emoji:    &discordgo.ComponentEmoji{Name: "🔒"},
							},
							discordgo.Button{
								Label:    "ยกเลิก",
								Style:    discordgo.SecondaryButton,
								CustomID: "ticket_close_cancel",
							},
						},
					},
				},
			},
		})
		return true, nil

	case "ticket_close_cancel":
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{
				Embeds: []*discordgo.MessageEmbed{
					{
						Title:       "↩️ ยกเลิกการปิด Ticket",
						Description: "ยกเลิกการปิด Ticket แล้ว คุณสามารถสนทนาต่อได้ตามปกติครับ",
						Color:       0x5865F2,
					},
				},
				Components: []discordgo.MessageComponent{},
			},
		})
		return true, nil

	case "ticket_close_no_archive":
		if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}); err != nil {
			return true, err
		}
		if err := h.deleteWithoutArchive(ctx, s, i); err != nil {
			msg := "ลบห้องไม่ได้ โปรดตรวจนโยบายใน /setup สิทธิ์ของบอท และกดปิด Ticket อีกครั้ง"
			_, err = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &msg, Components: &[]discordgo.MessageComponent{}, Embeds: &[]*discordgo.MessageEmbed{}})
			return true, err
		}
		return true, nil
	case "ticket_close_confirm":
		message, err := h.startTicketClose(ctx, s, i, "ปิดโดยผู้ใช้")
		if err != nil {
			message = "ตรวจสอบ Ticket ไม่สำเร็จ โปรดลองอีกครั้ง"
		}
		return true, s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{Content: message, Embeds: []*discordgo.MessageEmbed{}, Components: []discordgo.MessageComponent{}},
		})
	}

	return false, nil
}

func (h *handler) createTicket(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	guildID := i.GuildID
	userID := i.Member.User.ID

	// Serialize repeated clicks until the new channel is recorded in SQLite.
	key := [2]string{guildID, userID}
	if _, busy := h.creating.LoadOrStore(key, true); busy {
		ticketCreateFailure(s, i, "กำลังเปิด Ticket ของคุณ กรุณารอสักครู่")
		return
	}
	defer h.creating.Delete(key)
	// Check if user already has an open ticket
	existingCh, err := h.Store.GetActiveTicket(ctx, guildID, userID)
	if err != nil {
		ticketCreateFailure(s, i, "ตรวจสอบ Ticket เดิมไม่ได้ กรุณาลองอีกครั้ง")
		return
	}
	opening, err := h.findTicketOpening(ctx, guildID, userID)
	if err != nil {
		ticketCreateFailure(s, i, "ตรวจสอบงานเปิด Ticket ไม่สำเร็จ กรุณาลองอีกครั้ง")
		return
	}
	if existingCh != "" {
		ch, lookupErr := s.Channel(existingCh, discordgo.WithContext(ctx))
		if unknownChannel(lookupErr) {
			if err := h.markClosed(ctx, existingCh); err != nil {
				ticketCreateFailure(s, i, "อัปเดตสถานะ Ticket เดิมไม่สำเร็จ กรุณาลองอีกครั้ง")
				return
			}
			existingCh = ""
			if opening != nil {
				if err := h.discardTicketOpening(ctx, guildID, userID, opening); err != nil {
					ticketCreateFailure(s, i, "อัปเดตสถานะ Ticket เดิมไม่สำเร็จ กรุณาลองอีกครั้ง")
					return
				}
				opening = nil
			}
		} else if lookupErr != nil || !ticketTextChannel(ch, existingCh, guildID) {
			ticketCreateFailure(s, i, "ตรวจสอบห้อง Ticket เดิมไม่ได้ กรุณาลองอีกครั้ง")
			return
		}
	}
	if existingCh != "" && opening == nil {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Embeds: []*discordgo.MessageEmbed{
					{
						Title:       "⚠️ พบห้อง Ticket เดิมของคุณ",
						Description: fmt.Sprintf("คุณมีห้อง Ticket ที่เปิดอยู่แล้วที่ <#%s>\nกรุณาใช้งานห้องเดิมก่อนครับ", existingCh),
						Color:       0xFEE75C,
					},
				},
				Flags: discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	cfg, err := h.Store.GetTicketConfig(ctx, guildID)
	if err != nil {
		ticketCreateFailure(s, i, "อ่านการตั้งค่า Ticket ไม่สำเร็จ กรุณาลองอีกครั้ง")
		return
	}
	if cfg.SupportRole == guildID {
		ticketCreateFailure(s, i, "ให้ผู้ดูแลเปลี่ยนยศทีมงานจาก @everyone ก่อนเปิด Ticket")
		return
	}
	if opening == nil {
		opening, err = h.reserveTicketOpening(ctx, guildID, userID)
		if err != nil {
			ticketCreateFailure(s, i, "ออกเลข Ticket ไม่สำเร็จ กรุณาลองอีกครั้ง")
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
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Embeds: []*discordgo.MessageEmbed{
					{
						Title:       "❌ เกิดข้อผิดพลาด",
						Description: "ยังเปิดห้อง Ticket ไม่สำเร็จ กรุณาตรวจสิทธิ์บอทหรือลองอีกครั้ง",
						Color:       0xED4245,
					},
				},
				Flags: discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	if err := h.Store.CreateTicket(ctx, ch.ID, guildID, userID, ticketNum, opening.created); err != nil {
		ticketCreateFailure(s, i, fmt.Sprintf("สร้างห้อง <#%s> แล้ว แต่บันทึก Ticket ไม่สำเร็จ กรุณากดเปิด Ticket อีกครั้งเพื่อใช้ห้องเดิม", ch.ID))
		return
	}
	h.finishOpening(ctx, s, i, ch.ID, opening, cfg.SupportRole)
}

func (h *handler) finishOpening(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, channel string, opening *ticketOpening, supportRole string) {
	userID := i.Member.User.ID
	if opening.welcomeStarted {
		found, err := h.ticketWelcomeFound(ctx, s, channel)
		if err != nil {
			ticketCreateFailure(s, i, "ตรวจสอบปุ่มปิด Ticket ไม่สำเร็จ กรุณาลองอีกครั้ง")
			return
		}
		if found {
			h.completeOpening(ctx, s, i, channel, opening)
			return
		}
	}
	if _, err := h.Store.SQL().ExecContext(ctx, `UPDATE ticket_openings SET welcome_started=1 WHERE guild=? AND owner_id=? AND ticket_num=?`, i.GuildID, userID, opening.number); err != nil {
		ticketCreateFailure(s, i, "บันทึกสถานะปุ่มปิด Ticket ไม่สำเร็จ กรุณาลองอีกครั้ง")
		return
	}
	// Send initial message in ticket channel
	mentionText := fmt.Sprintf("<@%s>", userID)
	if supportRole != "" {
		mentionText += fmt.Sprintf(" <@&%s>", supportRole)
	}

	ticketEmbed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🎫 Ticket #%04d", opening.number),
		Description: fmt.Sprintf("สวัสดี <@%s> ขอบคุณที่ติดต่อเรา กรุณาแจ้งรายละเอียดหรือคำถามที่คุณต้องการความช่วยเหลือ ทีมงานจะเข้ามาตอบกลับโดยเร็วที่สุดครับ", userID),
		Color:       0x5865F2,
		Fields: []*discordgo.MessageEmbedField{
			{Name: "ผู้เปิด Ticket", Value: fmt.Sprintf("<@%s>", userID), Inline: true},
			{Name: "เวลาที่เปิด", Value: fmt.Sprintf("<t:%d:F>", opening.created), Inline: true},
		},
	}

	closeBtn := discordgo.Button{
		Label:    "🔒 ปิด Ticket",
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
		ticketCreateFailure(s, i, fmt.Sprintf("เปิด Ticket ที่ <#%s> แล้ว แต่ส่งปุ่มปิดไม่ได้ กรุณากดเปิด Ticket อีกครั้ง", channel))
		return
	}
	h.completeOpening(ctx, s, i, channel, opening)
}

func (h *handler) completeOpening(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, channel string, opening *ticketOpening) {
	if err := h.discardTicketOpening(ctx, i.GuildID, i.Member.User.ID, opening); err != nil {
		ticketCreateFailure(s, i, fmt.Sprintf("เปิด Ticket ที่ <#%s> แล้ว แต่บันทึกสถานะปุ่มปิดไม่ได้", channel))
		return
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{
				{
					Title:       "✅ สร้าง Ticket สำเร็จ",
					Description: fmt.Sprintf("สร้างห้อง Ticket ของคุณเรียบร้อยแล้ว: <#%s>", channel),
					Color:       0x57F287,
				},
			},
			Flags: discordgo.MessageFlagsEphemeral,
		},
	})
}

func ticketCreateFailure(s *discordgo.Session, i *discordgo.InteractionCreate, message string) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Content: message, Flags: discordgo.MessageFlagsEphemeral},
	})
}

func allowedSupportRoles(id string) []string {
	if id == "" {
		return nil
	}
	return []string{id}
}
