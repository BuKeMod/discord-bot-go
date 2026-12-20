package utility_ticket

import (
	"context"
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/featureutil"
)

func (h *handler) Render(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) error {
	if !ticketAdmin(i) || i.GuildID == "" {
		return ticketSettingsReply(s, i, "เฉพาะ Administrator ในเซิร์ฟเวอร์เท่านั้น")
	}
	cfg, err := h.Store.GetTicketConfig(ctx, i.GuildID)
	if err != nil {
		return err
	}
	rows := []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{MenuType: discordgo.ChannelSelectMenu, CustomID: "settings:ticket:panel", Placeholder: "ห้องที่สมาชิกกดขอความช่วยเหลือ", MinValues: intP(1), MaxValues: 1, ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText}}}},
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{MenuType: discordgo.ChannelSelectMenu, CustomID: "settings:ticket:category", Placeholder: "หมวดสำหรับห้องสนทนา (เลือกเพิ่มได้)", MinValues: intP(1), MaxValues: 1, ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildCategory}}}},
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{MenuType: discordgo.ChannelSelectMenu, CustomID: "settings:ticket:transcript", Placeholder: "ห้องส่วนตัวสำหรับเก็บบทสนทนา", MinValues: intP(1), MaxValues: 1, ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText}}}},
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{MenuType: discordgo.ChannelSelectMenu, CustomID: "settings:ticket:log", Placeholder: "ห้องบันทึกการเปิดและปิดคำขอ (เลือกเพิ่มได้)", MinValues: intP(1), MaxValues: 1, ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText}}}},
		featureutil.Row(featureutil.Button("settings:ticket:start", "ตั้งค่าแบบง่าย"), featureutil.Button("settings:ticket:policy_page", "ทีมและวิธีปิด"), featureutil.Button("settings:ticket:review", "วางปุ่มรับเรื่อง"), featureutil.Button("settings:ticket:clear", "ล้างค่า"), featureutil.Button("setup_home", "หน้าหลัก")),
	}
	role := "ผู้ดูแลเซิร์ฟเวอร์"
	if cfg.SupportRoleID != "" {
		role += " และ <@&" + cfg.SupportRoleID + ">"
	}
	modes, err := h.Store.GetGuildModules(ctx, i.GuildID)
	if err != nil {
		return err
	}
	desc := fmt.Sprintf("**%s**\nผู้รับเรื่อง · %s\nห้องขอความช่วยเหลือ · %s\nหมวดห้องสนทนา · %s\nเก็บบทสนทนา · %s\nบันทึกการเปิดและปิด · %s\nเลือกห้องด้านล่างเพื่อบันทึกทีละรายการ การเลือกห้องยังไม่ส่งปุ่มให้สมาชิก", policyLabel(modes), role, featureutil.ChannelLabel(cfg.PanelChannelID), featureutil.ChannelLabel(cfg.CategoryID), featureutil.ChannelLabel(cfg.TranscriptChannelID), featureutil.ChannelLabel(cfg.LogChannelID))
	if cfg.SendOwnerCopy {
		desc += "\nส่งสำเนาให้ผู้เปิดคำขอเมื่อเก็บประวัติ"
	} else {
		desc += "\nไม่ส่งสำเนาเพิ่มเติมให้ผู้เปิดคำขอ"
	}
	if !modes["tickets"] {
		desc = "ระบบรับเรื่องปิดอยู่ · เปิดได้ในเมนูหลัก\n" + desc
	}
	return featureutil.Menu(s, i, "ตั้งค่ารับเรื่องจากสมาชิก", desc, rows...)
}
func policyLabel(m map[string]bool) string {
	switch {
	case m["ticket_no_archive"] && m["ticket_transcripts"]:
		return "วิธีปิดขัดแย้งกัน กรุณาเลือกใหม่"
	case m["ticket_no_archive"]:
		return "ลบห้องถาวรเมื่อยืนยันปิด โดยไม่เก็บประวัติ"
	case m["ticket_transcripts"]:
		return "เก็บประวัติก่อนปิดและเก็บห้องเดิมไว้"
	default:
		return "ยังไม่ได้เลือกวิธีปิดคำขอ"
	}
}
func (h *handler) Handle(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) error {
	if !ticketAdmin(i) || i.GuildID == "" || h.Store == nil {
		return ticketSettingsReply(s, i, "เฉพาะ Administrator ในเซิร์ฟเวอร์เท่านั้น")
	}
	if _, busy := h.configuring.LoadOrStore(i.GuildID, true); busy {
		return ticketSettingsReply(s, i, "กำลังตั้งค่ารับเรื่อง กรุณารอสักครู่")
	}
	defer h.configuring.Delete(i.GuildID)
	id := i.MessageComponentData().CustomID
	parts := strings.Split(id, ":")
	if len(parts) != 3 || parts[0] != "settings" || parts[1] != "ticket" {
		return ticketSettingsReply(s, i, "ตัวเลือกไม่ถูกต้อง")
	}
	cfg, err := h.Store.GetTicketConfig(ctx, i.GuildID)
	if err != nil {
		return err
	}
	action := parts[2]
	if action == "start" || action == "auto" || action == "pick" || action == "review" || strings.HasPrefix(action, "publish_") || strings.HasPrefix(action, "logplan_") || strings.HasPrefix(action, "applylog_") || strings.HasPrefix(action, "apply_") {
		return h.wizard(ctx, s, i, cfg, action)
	}
	policySaved := false
	vals := i.MessageComponentData().Values
	back := featureutil.Button("settings:ticket:home", "กลับหน้ารับเรื่อง")
	if action == "home" {
		return h.Render(ctx, s, i)
	}
	if action == "policy_page" {
		copyID, label := "settings:ticket:copy_on", "เปิดส่งสำเนาให้ผู้ขอ"
		if cfg.SendOwnerCopy {
			copyID, label = "settings:ticket:copy_off", "หยุดส่งสำเนาให้ผู้ขอ"
		}
		return featureutil.Menu(s, i, "ใครรับเรื่อง และเมื่อปิดจะทำอย่างไร?", "หากไม่เลือกยศ ผู้ดูแลเซิร์ฟเวอร์จะรับเรื่องเอง เลือกเก็บประวัติเพื่อบันทึกบทสนทนาและเก็บห้องเดิมไว้",
			featureutil.Row(discordgo.SelectMenu{MenuType: discordgo.RoleSelectMenu, CustomID: "settings:ticket:role", Placeholder: "เพิ่มยศทีมช่วยเหลือ", MinValues: intP(1), MaxValues: 1}),
			featureutil.Row(featureutil.Button("settings:ticket:archive", "เก็บประวัติก่อนปิด"), featureutil.Button("settings:ticket:no_archive", "ลบโดยไม่เก็บประวัติ…")),
			featureutil.Row(featureutil.Button(copyID, label), back))
	}
	if action == "no_archive" {
		return featureutil.Menu(s, i, "เปลี่ยนวิธีปิดทุกคำขอ?", "เมื่อยืนยันปิด ห้องจะถูกลบถาวรและกู้บทสนทนาไม่ได้ รวมถึงคำขอที่เปิดอยู่", featureutil.Row(discordgo.Button{Style: discordgo.DangerButton, CustomID: "settings:ticket:confirm_delete_policy", Label: "ยืนยันเปลี่ยนวิธีปิด"}, back))
	}
	fields := map[string]string{"panel_channel_id": "ห้องขอความช่วยเหลือ", "category": "หมวดหมู่", "support_role": "ยศทีมช่วยเหลือ", "transcript_channel_id": "ห้องเก็บประวัติ", "log_channel_id": "ห้องบันทึกเหตุการณ์"}
	if action == "clear" {
		opts := []discordgo.SelectMenuOption{}
		for _, key := range []string{"panel_channel_id", "category", "support_role", "transcript_channel_id", "log_channel_id"} {
			opts = append(opts, discordgo.SelectMenuOption{Value: key, Label: fields[key]})
		}
		return featureutil.Menu(s, i, "ล้างการตั้งค่า", "ห้องและข้อความจะยังอยู่ หากล้างห้องเก็บประวัติจะปิดคำขอแบบเก็บประวัติไม่ได้จนกว่าจะเลือกใหม่", featureutil.Row(discordgo.SelectMenu{CustomID: "settings:ticket:clear_pick", Placeholder: "เลือกรายการที่จะล้าง", Options: opts, MaxValues: 1}), featureutil.Row(back))
	}
	if action == "clear_pick" && len(vals) == 1 && fields[vals[0]] != "" {
		return featureutil.Menu(s, i, "ล้าง"+fields[vals[0]]+"?", "ล้างเฉพาะค่าที่บันทึกไว้ ไม่ลบห้อง ยศ หรือข้อความ", featureutil.Row(featureutil.Button("settings:ticket:clear_"+vals[0], "ยืนยันล้างค่า"), back))
	}
	if key, ok := strings.CutPrefix(action, "clear_"); ok && fields[key] != "" {
		if err := h.Store.UpdateTicketConfigField(ctx, i.GuildID, key, ""); err != nil {
			return err
		}
		return h.Render(ctx, s, i)
	}
	field := ""
	var value any
	switch action {
	case "copy_on", "copy_off":
		cfg.SendOwnerCopy = action == "copy_on"
		field, value = "send_owner_copy", cfg.SendOwnerCopy
	case "archive":
		if err := h.Store.SetTicketPolicy(ctx, i.GuildID, true); err != nil {
			return ticketSettingsReply(s, i, "นโยบายนี้ถูกจำกัดหรือบันทึกไม่ได้")
		}
		cfg.ArchivePolicy = "archive"
		policySaved = true
	case "confirm_delete_policy":
		if err := h.Store.SetTicketPolicy(ctx, i.GuildID, false); err != nil {
			return ticketSettingsReply(s, i, "นโยบายนี้ถูกจำกัดหรือบันทึกไม่ได้")
		}
		cfg.ArchivePolicy = "no_archive"
		policySaved = true
	case "panel", "category", "transcript", "log", "role":
		if len(vals) != 1 {
			return ticketSettingsReply(s, i, "กรุณาเลือกหนึ่งรายการ")
		}
		id := vals[0]
		if action == "role" {
			if id == i.GuildID {
				return ticketSettingsReply(s, i, "ห้ามเลือก @everyone")
			}
			role, er := s.State.Role(i.GuildID, id)
			if er != nil || role == nil || role.ID != id || role.Name == "@everyone" {
				return ticketSettingsReply(s, i, "เลือกยศทีมช่วยเหลือที่ถูกต้อง")
			}
			cfg.SupportRoleID = id
			field, value = "support_role", id
		} else {
			ch, er := s.Channel(id, discordgo.WithContext(ctx))
			if er != nil || ch == nil || ch.ID != id || ch.GuildID != i.GuildID {
				return ticketSettingsReply(s, i, "เลือกห้องจากเซิร์ฟเวอร์นี้เท่านั้น")
			}
			switch action {
			case "panel":
				if ch.Type != discordgo.ChannelTypeGuildText {
					return ticketSettingsReply(s, i, "ห้องขอความช่วยเหลือต้องอยู่ในห้องข้อความ")
				}
				if id == cfg.TranscriptChannelID {
					return ticketSettingsReply(s, i, "ห้องขอความช่วยเหลือและห้องเก็บประวัติ ต้องแยกกัน")
				}
				cfg.PanelChannelID = id
				field, value = "panel_channel_id", id
			case "category":
				if ch.Type != discordgo.ChannelTypeGuildCategory {
					return ticketSettingsReply(s, i, "เลือกหมวดสำหรับห้องสนทนา")
				}
				cfg.CategoryID = id
				field, value = "category", id
			case "transcript":
				if ch.Type != discordgo.ChannelTypeGuildText || id == cfg.PanelChannelID {
					return ticketSettingsReply(s, i, "ห้องเก็บประวัติต้องแยกจากห้องขอความช่วยเหลือ")
				}
				cfg.TranscriptChannelID = id
				if issue := h.archiveIssue(ctx, s, i.GuildID, cfg); issue != "" {
					return ticketSettingsReply(s, i, issue)
				}
				field, value = "transcript_channel_id", id
			case "log":
				if ch.Type != discordgo.ChannelTypeGuildText {
					return ticketSettingsReply(s, i, "ห้องบันทึกเหตุการณ์ต้องเป็นห้องข้อความ")
				}
				cfg.LogChannelID = id
				field, value = "log_channel_id", id
			}
		}
	default:
		return ticketSettingsReply(s, i, "ไม่รู้จักการตั้งค่า")
	}
	if !policySaved {
		if err := h.Store.UpdateTicketConfigField(ctx, i.GuildID, field, value); err != nil {
			return err
		}
	}
	return h.Render(ctx, s, i)
}

func ticketAdmin(i *discordgo.InteractionCreate) bool {
	return i != nil && i.Member != nil && i.Member.Permissions&discordgo.PermissionAdministrator != 0
}

func intP(n int) *int { return &n }
func ticketSettingsReply(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) error {
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: msg, Flags: discordgo.MessageFlagsEphemeral}})
}
