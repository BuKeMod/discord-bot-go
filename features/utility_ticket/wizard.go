package utility_ticket

import (
	"context"
	"fmt"
	"github.com/bwmarrin/discordgo"
	u "personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/storage"
	"strconv"
	"strings"
)

const (
	supportCategory = "ศูนย์ช่วยเหลือ"
	supportPanel    = "ขอความช่วยเหลือ"
	supportArchive  = "ประวัติคำขอ"
	supportLog      = "บันทึกการรับเรื่อง"
)

func (h *handler) wizard(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, c storage.TicketConfig, action string) error {
	back := u.Button("settings:ticket:start", "ย้อนกลับ")
	home := u.Button("setup_home", "หน้าหลัก")
	advanced := u.Button("settings:ticket:home", "ตั้งค่าเพิ่มเติม")
	if action == "start" {
		label := "สร้างห้องให้ฉัน"
		intro := "สมาชิกกดปุ่มเพื่อเปิดห้องส่วนตัวกับผู้ดูแล ดูตัวอย่างก่อนยืนยันได้เลย"
		if c.PanelChannelID != "" {
			label = "ใช้ห้องที่ตั้งไว้"
			intro += "\nจุดรับเรื่องเดิม · " + u.ChannelLabel(c.PanelChannelID)
		}
		rows := []discordgo.MessageComponent{u.Row(discordgo.Button{Label: label, CustomID: "settings:ticket:auto", Style: discordgo.PrimaryButton}, advanced, home)}
		if c.PanelChannelID == "" {
			rows = append(rows, u.Row(discordgo.SelectMenu{MenuType: discordgo.ChannelSelectMenu, CustomID: "settings:ticket:pick", Placeholder: "หรือใช้ห้องเดิมที่สมาชิกมองเห็น", ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText}, MaxValues: 1, MinValues: intP(1)}))
		}
		return u.Menu(s, i, "1/2 · ให้สมาชิกขอความช่วยเหลือที่ไหน?", intro, rows...)
	}
	if action == "review" {
		if c.PanelChannelID == "" {
			return u.Menu(s, i, "ยังไม่ได้เลือกห้อง", "เลือกห้องที่จะวางปุ่มก่อน หรือให้บอตสร้างห้องให้", u.Row(back, advanced))
		}
		return u.Menu(s, i, "ยืนยันวางปุ่มรับเรื่อง?", "ห้อง · "+u.ChannelLabel(c.PanelChannelID)+"\nใช้การตั้งค่าเดิม ไม่สร้างห้องเพิ่ม\n"+archivePolicyLabel(c.ArchivePolicy), u.Row(u.Button("settings:ticket:publish_"+c.PanelChannelID, "ยืนยันวางปุ่ม"), advanced))
	}
	withLog := strings.HasPrefix(action, "logplan_") || strings.HasPrefix(action, "applylog_")
	if action == "auto" || action == "pick" || strings.HasPrefix(action, "logplan_") {
		panel := c.PanelChannelID
		if withLog {
			panel = strings.TrimPrefix(action, "logplan_")
			if panel == "new" {
				panel = ""
			}
		}
		if action == "pick" {
			v := i.MessageComponentData().Values
			if len(v) != 1 || panel != "" {
				return ticketSettingsReply(s, i, "กรุณาเลือกห้องใหม่อีกครั้ง")
			}
			panel = v[0]
		}
		describe := func(id, name string) string {
			if id == "" {
				return "สร้าง " + name
			}
			return "ใช้ " + u.ChannelLabel(id)
		}
		desc := "• หมวด · " + describe(c.CategoryID, supportCategory) + "\n• สมาชิกเห็นปุ่ม · " + describe(panel, "#"+supportPanel) + "\n• เก็บบทสนทนา · " + describe(c.TranscriptChannelID, "#"+supportArchive) + "\nผู้ดูแลเซิร์ฟเวอร์รับเรื่อง"
		if c.SupportRoleID != "" {
			desc += " ร่วมกับ <@&" + c.SupportRoleID + ">"
		}
		desc += "\nเปิดระบบรับเรื่องและบันทึกบทสนทนาก่อนปิดทุกคำขอ เก็บห้องเดิมไว้ ห้องประวัติที่สร้างใหม่ให้เฉพาะผู้ดูแลและบอตอ่าน"
		if c.SendOwnerCopy {
			desc += " และส่งสำเนาถึงผู้เปิดคำขอด้วย"
		}
		if panel == "" {
			panel = "new"
		}
		apply := "apply_"
		if withLog {
			apply = "applylog_"
			desc += "\n• บันทึกการเปิดและปิด · " + describe(c.LogChannelID, "#"+supportLog) + " (สำหรับผู้ดูแล)"
		}
		buttons := []discordgo.MessageComponent{discordgo.Button{CustomID: "settings:ticket:" + apply + panel, Label: "ยืนยันเก็บประวัติและเปิดรับเรื่อง", Style: discordgo.SuccessButton}}
		if !withLog && c.LogChannelID == "" {
			buttons = append(buttons, u.Button("settings:ticket:logplan_"+panel, "เพิ่มห้องบันทึกการเปิดและปิด"))
		}
		return u.Menu(s, i, "2/2 · ตรวจรายการก่อนเปิดรับเรื่อง", desc, u.Row(buttons...), u.Row(back, home))
	}
	kind, selected, _ := strings.Cut(action, "_")
	if selected != "new" {
		if _, err := strconv.ParseUint(selected, 10, 64); err != nil {
			return ticketSettingsReply(s, i, "กรุณาเลือกห้องอีกครั้ง")
		}
	}
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}); err != nil {
		return err
	}
	var issue string
	var remove bool
	if kind == "publish" {
		if c.PanelChannelID != selected {
			issue = "ห้องที่เลือกเปลี่ยนแล้ว กรุณาตรวจอีกครั้ง"
		} else {
			remove, issue = h.closeReadiness(ctx, s, i.GuildID, c, "")
			if issue == "" {
				issue = h.publish(ctx, s, i.GuildID, c, remove)
			}
		}
	} else {
		issue = h.provision(ctx, s, i.GuildID, &c, selected, withLog)
	}
	title, desc, color := "เปิดรับเรื่องแล้ว", "สมาชิกกดขอความช่วยเหลือได้ที่ "+u.ChannelLabel(c.PanelChannelID)+"\nเก็บบทสนทนาใน "+u.ChannelLabel(c.TranscriptChannelID), 0x57F287
	if remove {
		desc = "เปิดรับเรื่องที่ " + u.ChannelLabel(c.PanelChannelID) + " เมื่อปิดจะลบห้องถาวรโดยไม่เก็บประวัติ"
	} else if c.TranscriptChannelID == "" {
		desc = "เปิดรับเรื่องที่ " + u.ChannelLabel(c.PanelChannelID) + " ส่งประวัติให้ผู้ขอทางข้อความส่วนตัว"
	}
	rows := []discordgo.MessageComponent{u.Row(advanced, u.Button("setup_doctor", "ตรวจความพร้อม"), home)}
	if issue != "" {
		title, desc, color = "ตั้งค่ายังไม่เสร็จ", issue+"\nห้องที่บันทึกแล้วจะถูกใช้ต่อเมื่อเริ่มใหม่", 0xFEE75C
		rows = []discordgo.MessageComponent{u.Row(back, advanced, home)}
	}
	_, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Embeds: &[]*discordgo.MessageEmbed{{Title: title, Description: desc, Color: color}}, Components: &rows, AllowedMentions: &discordgo.MessageAllowedMentions{}})
	return err
}

// Persist each confirmed channel before creating the next. Never claim an
// unrelated channel solely because its name matches an interrupted setup.
func (h *handler) provision(ctx context.Context, s *discordgo.Session, g string, c *storage.TicketConfig, selected string, withLog bool) string {
	allowed, policyErr := h.Store.ArchivePolicyAllowed(ctx, g, "channel")
	if policyErr != nil || !allowed {
		return "วิธีเก็บประวัติในห้องถูกจำกัดโดยเจ้าของบอตหรือยังตรวจไม่ได้"
	}
	if !h.Config.HasMessageContent() {
		return "ให้เจ้าของบอตอนุญาตเก็บประวัติและเปิดสิทธิ์อ่านเนื้อหาข้อความ (Message Content Intent) ก่อน"
	}
	_, err := h.Store.GetGuildModules(ctx, g)
	if err != nil {
		return "อ่านการตั้งค่าไม่ได้"
	}
	if c.ArchivePolicy == "no_archive" || c.ArchivePolicy == "dm" {
		return "พบวิธีปิดแบบเดิม หากต้องการเก็บประวัติในเซิร์ฟเวอร์ ให้เลือกเก็บประวัติก่อนปิดในเมนูตั้งค่าเพิ่มเติมก่อน"
	}
	if selected != "new" {
		if c.PanelChannelID != "" && selected != c.PanelChannelID {
			return "มีการเปลี่ยนห้องรับเรื่องแล้ว กรุณาตรวจรายการอีกครั้ง"
		}
		c.PanelChannelID = selected
	}
	bot, err := s.GuildMember(g, h.BotID, discordgo.WithContext(ctx))
	if err != nil || bot == nil {
		return "ตรวจสิทธิ์บอตไม่ได้"
	}
	roles, err := s.GuildRoles(g, discordgo.WithContext(ctx))
	if err != nil {
		return "ตรวจยศของบอตไม่ได้"
	}
	const read = discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory
	const send = discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks
	const needed = discordgo.PermissionManageChannels | discordgo.PermissionManageRoles | read | send | discordgo.PermissionAttachFiles
	can := func(ch *discordgo.Channel, perm int64) bool {
		return u.ChannelPermissions(g, h.BotID, bot.Roles, roles, ch)&perm == perm
	}
	if !can(nil, needed) {
		return "ให้บอตจัดการช่องและสิทธิ์ ดูห้อง อ่านประวัติ ส่งข้อความ ฝังลิงก์ และแนบไฟล์ได้ก่อน"
	}
	if c.SupportRoleID != "" {
		found := false
		for _, r := range roles {
			if r != nil && r.ID == c.SupportRoleID && r.ID != g {
				found = true
			}
		}
		if !found {
			return "ยศทีมช่วยเหลือเดิมใช้ไม่ได้ กรุณาเลือกใหม่หรือล้างค่ายศ"
		}
	}
	channels, err := s.GuildChannels(g, discordgo.WithContext(ctx))
	if err != nil {
		return "อ่านรายการห้องไม่ได้ กรุณาลองใหม่"
	}
	type resource struct {
		field, name string
		id          *string
		kind        discordgo.ChannelType
	}
	items := []resource{{"category", supportCategory, &c.CategoryID, discordgo.ChannelTypeGuildCategory}, {"transcript_channel_id", supportArchive, &c.TranscriptChannelID, discordgo.ChannelTypeGuildText}, {"panel_channel_id", supportPanel, &c.PanelChannelID, discordgo.ChannelTypeGuildText}}
	if withLog {
		items = append(items, resource{"log_channel_id", supportLog, &c.LogChannelID, discordgo.ChannelTypeGuildText})
	}
	for _, item := range items {
		var found *discordgo.Channel
		for _, ch := range channels {
			if ch == nil || ch.GuildID != g {
				continue
			}
			if *item.id == "" && ch.Name == item.name {
				return "พบ " + item.name + " อยู่แล้ว เลือกห้องเดิมในตั้งค่าเพิ่มเติมเพื่อป้องกันการสร้างซ้ำ"
			}
			if ch.ID == *item.id {
				found = ch
			}
		}
		if *item.id == "" {
			continue
		}
		if found == nil || found.Type != item.kind || found.NSFW {
			return "ไม่พบห้องที่เลือกหรือประเภทไม่ถูกต้อง กรุณาตรวจ " + item.name
		}
		if item.field == "category" && !can(found, needed) {
			return "ให้บอตจัดการห้องและสิทธิ์ในหมวดที่เลือกได้ก่อน"
		}
		if item.field == "panel_channel_id" {
			if !can(found, read|send) || u.ChannelPermissions(g, "", nil, roles, found)&read != read {
				return "เลือกห้องที่สมาชิกทั่วไปเห็นและอ่านประวัติได้ และให้บอตส่งข้อความกับฝังลิงก์ได้"
			}
			if t, e := h.Store.GetTicket(ctx, found.ID); e != nil || t != nil {
				return "เลือกห้องทั่วไปที่ไม่ใช่ห้องสนทนาส่วนตัว"
			}
		}
	}
	if c.TranscriptChannelID != "" {
		if issue := h.archiveIssue(ctx, s, g, *c); issue != "" {
			return issue
		}
	}
	for _, item := range items {
		if *item.id != "" {
			continue
		}
		data := discordgo.GuildChannelCreateData{Name: item.name, Type: item.kind, ParentID: c.CategoryID}
		if item.field == "transcript_channel_id" || item.field == "log_channel_id" {
			data.PermissionOverwrites = []*discordgo.PermissionOverwrite{{ID: g, Type: discordgo.PermissionOverwriteTypeRole, Deny: discordgo.PermissionViewChannel}, {ID: h.BotID, Type: discordgo.PermissionOverwriteTypeMember, Allow: read | send | discordgo.PermissionAttachFiles}}
		} else if item.field == "panel_channel_id" {
			data.PermissionOverwrites = []*discordgo.PermissionOverwrite{{ID: g, Type: discordgo.PermissionOverwriteTypeRole, Allow: read}, {ID: h.BotID, Type: discordgo.PermissionOverwriteTypeMember, Allow: read | send}}
		}
		ch, e := s.GuildChannelCreateComplex(g, data, discordgo.WithContext(ctx), discordgo.WithRestRetries(0))
		if e != nil || ch == nil || ch.ID == "" || ch.GuildID != g || ch.Type != item.kind {
			return "สร้าง " + item.name + " ไม่สำเร็จ ตรวจห้องและสิทธิ์ก่อนลองใหม่"
		}
		if e = h.Store.UpdateTicketConfigField(ctx, g, item.field, ch.ID); e != nil {
			return "สร้าง " + u.ChannelLabel(ch.ID) + " แล้วแต่บันทึกไม่ได้ กรุณาเลือกห้องนี้ในตั้งค่าเพิ่มเติม"
		}
		*item.id = ch.ID
	}
	if issue := h.archiveIssue(ctx, s, g, *c); issue != "" {
		return issue
	}
	if selected != "new" {
		if err := h.Store.UpdateTicketConfigField(ctx, g, "panel_channel_id", selected); err != nil {
			return "บันทึกห้องที่เลือกไม่ได้"
		}
	}
	if err := h.Store.SetTicketPolicy(ctx, g, true); err != nil {
		return "บันทึกวิธีเก็บประวัติไม่ได้"
	}
	if err := h.Store.SetModuleEnabled(ctx, g, "tickets", true); err != nil {
		return "เปิดระบบรับเรื่องไม่ได้"
	}
	return h.publish(ctx, s, g, *c, false)
}
func (h *handler) publish(ctx context.Context, s *discordgo.Session, g string, c storage.TicketConfig, remove bool) string {
	if issue := h.openIssue(ctx, s, g, c); issue != "" {
		return issue
	}
	if issue := h.panelIssue(ctx, s, g, c.PanelChannelID, true); issue != "" {
		return issue
	}
	found, issue := h.findPanel(ctx, s, c.PanelChannelID)
	if issue != "" || found {
		return issue
	}
	button := u.Button("ticket_create", "ขอความช่วยเหลือ")
	button.Style = discordgo.PrimaryButton
	_, err := s.ChannelMessageSendComplex(c.PanelChannelID, &discordgo.MessageSend{
		Embeds:     []*discordgo.MessageEmbed{{Title: "ติดต่อผู้ดูแล", Description: "กดปุ่มเพื่อเปิดห้องส่วนตัวสำหรับแจ้งปัญหา", Footer: &discordgo.MessageEmbedFooter{Text: panelNotice(remove)}, Color: 0x5865F2}},
		Components: []discordgo.MessageComponent{u.Row(button)}, AllowedMentions: &discordgo.MessageAllowedMentions{},
	}, discordgo.WithContext(ctx), discordgo.WithRestRetries(0))
	if err != nil {
		return fmt.Sprintf("ยังวางปุ่มใน <#%s> ไม่สำเร็จ ตรวจสิทธิ์ส่งข้อความแล้วลองใหม่", c.PanelChannelID)
	}
	return ""
}

// Bound history reads. If the search is inconclusive, do not publish a duplicate.
func (h *handler) findPanel(ctx context.Context, s *discordgo.Session, channel string) (bool, string) {
	before := ""
	for page := 0; page < 5; page++ {
		messages, err := s.ChannelMessages(channel, 100, before, "", "", discordgo.WithContext(ctx))
		if err != nil {
			return false, "ตรวจปุ่มเดิมไม่ได้ ให้บอตอ่านประวัติในห้องรับเรื่องก่อน"
		}
		for _, msg := range messages {
			if msg == nil || msg.Author == nil || msg.Author.ID != h.BotID {
				continue
			}
			for _, component := range msg.Components {
				row, ok := component.(*discordgo.ActionsRow)
				if !ok {
					continue
				}
				for _, comp := range row.Components {
					if button, ok := comp.(*discordgo.Button); ok && button.CustomID == "ticket_create" && !button.Disabled {
						return true, ""
					}
				}
			}
		}

		if len(messages) < 100 {
			return false, ""
		}
		last := messages[len(messages)-1]
		if last == nil || last.ID == "" || last.ID == before {
			break
		}
		before = last.ID
	}
	return false, "ห้องนี้มีข้อความจำนวนมาก ตรวจปุ่มเดิมได้ไม่ครบ เลือกห้องรับเรื่องเฉพาะ หรือใช้ /ticket action:panel หลังตรวจห้องแล้ว"
}
