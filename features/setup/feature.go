package setup

import (
	"context"
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

const componentPrefix = "setup_"

type handler struct{ feature.Dependencies }

func New(d feature.Dependencies) feature.Module {
	h := &handler{Dependencies: d}
	admin := int64(discordgo.PermissionAdministrator)
	return feature.Module{
		Name: "setup", Group: "moderation", AlwaysEnabled: true,
		Commands: []feature.Command{{
			Definition: &discordgo.ApplicationCommand{
				Name: "setup", Description: "เปิดแผงตั้งค่า Welcome, Logs, Ticket และ Roles",
				DefaultMemberPermissions: &admin,
			},
			Execute: h.execute,
		}, {
			Definition: &discordgo.ApplicationCommand{
				Name: "repair", Description: "ตรวจหาและแก้การตั้งค่าห้องหรือยศที่ถูกลบ",
				DefaultMemberPermissions: &admin,
			},
			Execute: h.executeRepair,
		}},
		ComponentPrefix:  componentPrefix,
		ComponentHandler: h.handleComponent,
	}
}

func (h *handler) execute(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	if !isAdministrator(i) {
		return "⛔ เฉพาะผู้ดูแลระบบ (Administrator) เท่านั้นที่เปิดแผงตั้งค่าได้", nil
	}
	if i.GuildID == "" {
		return "คำสั่งนี้ใช้ได้ภายในเซิร์ฟเวอร์เท่านั้น", nil
	}
	embed, components, err := h.panel(ctx, i.GuildID, i.AppPermissions)
	if err != nil {
		return "⚠️ ไม่สามารถอ่านการตั้งค่าได้ กรุณาตรวจสอบว่าฐานข้อมูลพร้อมใช้งานแล้วลอง `/setup` อีกครั้ง", nil
	}
	feature.SetEmbed(ctx, embed)
	feature.SetComponents(ctx, components)
	return "", nil
}

func (h *handler) handleComponent(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (bool, error) {
	id := i.MessageComponentData().CustomID
	if !strings.HasPrefix(id, componentPrefix) {
		return false, nil
	}
	if !isAdministrator(i) {
		return true, respond(s, i, "⛔ เฉพาะผู้ดูแลระบบ (Administrator) เท่านั้นที่เปลี่ยนการตั้งค่าได้")
	}
	if i.GuildID == "" {
		return true, respond(s, i, "คำสั่งนี้ใช้ได้ภายในเซิร์ฟเวอร์เท่านั้น")
	}
	if h.Store == nil {
		return true, respond(s, i, "⚠️ ฐานข้อมูลไม่พร้อมใช้งานในขณะนี้")
	}
	if strings.HasPrefix(id, "setup_repair_") {
		return true, h.handleRepairComponent(ctx, s, i, id)
	}
	group := ""
	switch id {
	case "setup_welcome_channel":
		group = "welcome"
	case "setup_logs_channel":
		group = "logs"
	case "setup_ticket_channel":
		group = "tickets"
	}
	if group != "" && !h.Store.GroupAllowed(i.GuildID, group) {
		return true, respond(s, i, "กลุ่มนี้ถูกปิดโดยผู้ดูแลบอท จึงเปลี่ยนการตั้งค่าไม่ได้")
	}

	if id == "setup_features" {
		values := i.MessageComponentData().Values
		if len(values) != 1 || !h.canSelect(i.GuildID, values[0]) {
			return true, respond(s, i, "ตัวเลือกนี้ใช้ไม่ได้หรือเจ้าของบอทจำกัดไว้ กรุณารีเฟรช")
		}
		key := values[0]
		switch key {
		case "ticket_transcripts", "ticket_no_archive":
			if err := h.Store.SetTicketPolicy(ctx, i.GuildID, key == "ticket_transcripts"); err != nil {
				return true, respond(s, i, "เปลี่ยนนโยบาย Ticket ไม่สำเร็จ")
			}
		default:
			enabled, err := h.Store.ToggleModuleEnabled(ctx, i.GuildID, key)
			if err != nil {
				return true, respond(s, i, "เปลี่ยนการตั้งค่าไม่สำเร็จ")
			}
			if !enabled {
				feature.NotifyGroupDisabled(ctx, i.GuildID, key)
			}
		}
	} else if id != "setup_refresh" {
		values := i.MessageComponentData().Values
		if len(values) != 1 || values[0] == "" {
			return true, respond(s, i, "กรุณาเลือกห้องที่ต้องการ")
		}
		channel, err := s.Channel(values[0], discordgo.WithContext(ctx))
		if err != nil || channel == nil || channel.GuildID != i.GuildID || !isTextChannel(channel.Type) {
			return true, respond(s, i, "ตรวจสอบห้องที่เลือกไม่ได้ กรุณาเลือกห้องข้อความในเซิร์ฟเวอร์นี้ที่บอทมองเห็น แล้วลองใหม่")
		}
		switch id {
		case "setup_welcome_channel":
			current, err := h.Store.Welcome(ctx, i.GuildID)
			if err != nil {
				return true, respond(s, i, "อ่านการตั้งค่า Welcome ไม่สำเร็จ กรุณาลองใหม่อีกครั้ง")
			}
			if current.Message == "" {
				current.Message = "ยินดีต้อนรับ {user} สู่ {server}!"
			}
			current.Channel = channel.ID
			if err := h.Store.SetWelcome(ctx, i.GuildID, current); err != nil {
				return true, respond(s, i, "บันทึกห้อง Welcome ไม่สำเร็จ กรุณาตรวจสอบฐานข้อมูลแล้วลองใหม่")
			}
		case "setup_logs_channel":
			if err := h.Store.SetGeneralLogChannel(ctx, i.GuildID, channel.ID); err != nil {
				return true, respond(s, i, "บันทึกห้อง Logs ไม่สำเร็จ กรุณาตรวจสอบฐานข้อมูลแล้วลองใหม่")
			}
		case "setup_ticket_channel":
			if err := h.Store.SetLogChannel(ctx, i.GuildID, "ticket", channel.ID); err != nil {
				return true, respond(s, i, "บันทึกห้อง Ticket ไม่สำเร็จ กรุณาตรวจสอบฐานข้อมูลแล้วลองใหม่")
			}
		default:
			return true, respond(s, i, "ไม่รู้จักตัวเลือกนี้ กรุณาใช้แผงตั้งค่าใหม่")
		}
	} else if len(i.MessageComponentData().Values) != 0 {
		return true, respond(s, i, "ปุ่มรีเฟรชไม่รับค่าห้อง กรุณาลองใหม่")
	}

	embed, components, err := h.panel(ctx, i.GuildID, i.AppPermissions)
	if err != nil {
		return true, respond(s, i, "โหลดสถานะล่าสุดไม่ได้ กรุณากดรีเฟรชอีกครั้ง")
	}
	return true, s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{embed}, Components: components},
	})
}

func (h *handler) panel(ctx context.Context, guildID string, permissions int64) (*discordgo.MessageEmbed, []discordgo.MessageComponent, error) {
	if h.Store == nil || guildID == "" {
		return nil, nil, fmt.Errorf("setup requires a store and guild")
	}
	welcome, err := h.Store.Welcome(ctx, guildID)
	if err != nil {
		return nil, nil, err
	}
	logs, err := h.Store.AllLogChannels(ctx, guildID)
	if err != nil {
		return nil, nil, err
	}
	modules, err := h.Store.GetGuildModules(ctx, guildID)
	if err != nil {
		return nil, nil, err
	}
	status := func(key string) string {
		if !h.Store.GroupAllowed(guildID, key) {
			return "🔒 เจ้าของบอทจำกัดไว้"
		}
		return moduleStatus(modules[key])
	}
	members := h.Config.WelcomeEnabled || h.Config.MemberLogsEnabled
	content := h.Config.TicketTranscriptsEnabled || h.Config.MessageLogsEnabled
	policy := "ยังไม่เลือก · ระงับการปิดห้อง"
	if modules["ticket_transcripts"] {
		policy = "ต้องเก็บประวัติก่อนลบห้อง"
	} else if modules["ticket_no_archive"] {
		policy = "ลบห้องโดยไม่เก็บประวัติ"
	}
	lines := []string{
		"ห้องหรือยศถูกลบ ใช้ `/repair` เพื่อเลือกใหม่",
		"**Ticket** · " + status("tickets") + " · " + ticketDestination(logs),
		"**เมื่อปิด Ticket** · " + policy,
		"**Party** · " + status("party") + " · **Voice Activity** · " + status("voice"),
		"**Welcome** · " + status("welcome") + " · " + channelDisplay(welcome.Channel),
		"**Roles** · " + status("roles"),
		"**Logs** · " + status("logs") + " · " + commonLogChannel(logs),
		"**Member logs** · " + status("member_logs") + " · **Message logs** · " + status("message_logs"),
	}
	if !members {
		lines = append(lines, "⚠️ Welcome และ Member logs ขาด Server Members Intent")
	}
	if !content {
		lines = append(lines, "⚠️ Message logs และประวัติ Ticket ขาด Message Content Intent")
	}
	if missing := missingPermissions(permissions); len(missing) > 0 {
		lines = append(lines, "", "⚠️ ในห้องนี้บอทยังขาด "+strings.Join(missing, ", "))
	} else {
		lines = append(lines, "", "✅ สิทธิ์ที่ตรวจในห้องนี้ครบแล้ว")
	}
	embed := &discordgo.MessageEmbed{
		Title: "⚙️ ตั้งค่าบอทในเซิร์ฟเวอร์นี้", Color: 0x5865F2,
		Description: strings.Join(lines, "\n"),
		Fields: []*discordgo.MessageEmbedField{
			{Name: "เริ่มใช้งาน", Value: strings.Join([]string{
				"• เลือกฟีเจอร์หรือห้องด้านล่างเพื่อบันทึกทันที ใช้ `/module` สำหรับกลุ่มอื่น",
				"• ปรับข้อความด้วย `/welcome` ใช้ `{user}` และ `{server}` ได้",
				"• หากยังไม่ตั้งห้อง Ticket ประวัติจะส่งไปห้อง Logs ที่เลือก ควรตั้งห้อง Ticket ส่วนตัวก่อน",
				"• ใช้ `/roleconfig` อนุญาตยศให้สมาชิกเลือกด้วย `/role`",
			}, "\n")},
			{Name: "ตั้งค่าก่อนเปิดฟีเจอร์", Value: "ให้เจ้าของบอทเปิด Server Members Intent หรือ Message Content Intent ที่จำเป็นใน Developer Portal แล้วเริ่มบอทใหม่ เลือกฟีเจอร์ในแต่ละเซิร์ฟแยกกัน"},
		},
		Footer: &discordgo.MessageEmbedFooter{Text: "เฉพาะ Administrator · ตรวจสิทธิ์ในห้องปลายทางแยกด้วย"},
	}
	components := []discordgo.MessageComponent{
		channelSelector("setup_welcome_channel", "เลือกห้อง Welcome"),
		channelSelector("setup_logs_channel", "เลือกห้อง Logs"),
		channelSelector("setup_ticket_channel", "เลือกห้อง Ticket"),
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "รีเฟรชสถานะ", Style: discordgo.SecondaryButton, CustomID: "setup_refresh", Emoji: &discordgo.ComponentEmoji{Name: "🔄"}},
		}},
	}
	var options []discordgo.SelectMenuOption
	for _, item := range settings {
		if h.canSelect(guildID, item.Value) {
			options = append(options, item)
		}
	}
	if len(options) > 0 {
		components = append([]discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.SelectMenu{CustomID: "setup_features", Placeholder: "เปิด/ปิดฟีเจอร์ หรือเลือกนโยบาย Ticket", Options: options, MaxValues: 1},
		}}}, components...)
	}
	return embed, components, nil
}

func channelSelector(id, placeholder string) discordgo.ActionsRow {
	return discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.SelectMenu{
			MenuType: discordgo.ChannelSelectMenu, CustomID: id, Placeholder: placeholder,
			MinValues: intPtr(1), MaxValues: 1,
			ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText, discordgo.ChannelTypeGuildNews},
		},
	}}
}

func intPtr(value int) *int { return &value }

func isAdministrator(i *discordgo.InteractionCreate) bool {
	return i != nil && i.Member != nil && i.Member.Permissions&discordgo.PermissionAdministrator != 0
}

func isTextChannel(channelType discordgo.ChannelType) bool {
	return channelType == discordgo.ChannelTypeGuildText || channelType == discordgo.ChannelTypeGuildNews
}

func ticketDestination(logs map[string]string) string {
	target := storage.TicketLogTarget(logs)
	if target == "" {
		return "ส่งประวัติทาง DM ให้เจ้าของ Ticket"
	}
	if logs["ticket"] == "" {
		return "⚠️ ใช้ห้องสำรอง " + channelDisplay(target) + " ตรวจสิทธิ์ก่อนส่งประวัติ"
	}
	return channelDisplay(target)
}

func channelDisplay(id string) string {
	if id == "" {
		return "ยังไม่ได้ตั้งค่า"
	}
	return "<#" + id + ">"
}

func moduleStatus(enabled bool) string {
	if enabled {
		return "เปิด"
	}
	return "ปิด"
}

func commonLogChannel(channels map[string]string) string {
	var common string
	for _, kind := range []string{"voice", "message", "member", "mod"} {
		channel := channels[kind]
		if channel == "" {
			return "ยังไม่ได้ตั้งค่าครบทุกประเภท"
		}
		if common == "" {
			common = channel
		} else if common != channel {
			return "ตั้งค่าแยกตามประเภทแล้ว"
		}
	}
	return channelDisplay(common)
}

func missingPermissions(permissions int64) []string {
	if permissions&discordgo.PermissionAdministrator != 0 {
		return nil
	}
	needed := []struct {
		permission int64
		name       string
	}{
		{discordgo.PermissionViewChannel, "View Channel"},
		{discordgo.PermissionSendMessages, "Send Messages"},
		{discordgo.PermissionEmbedLinks, "Embed Links"},
		{discordgo.PermissionManageChannels, "Manage Channels"},
		{discordgo.PermissionManageRoles, "Manage Roles"},
	}
	var missing []string
	for _, item := range needed {
		if permissions&item.permission == 0 {
			missing = append(missing, item.name)
		}
	}
	return missing
}

func respond(s *discordgo.Session, i *discordgo.InteractionCreate, message string) error {
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Content: message, Flags: discordgo.MessageFlagsEphemeral},
	})
}

var settings = []discordgo.SelectMenuOption{
	{Label: "เปิด/ปิด Ticket", Value: "tickets"}, {Label: "เปิด/ปิด Party", Value: "party"},
	{Label: "เปิด/ปิด Voice Activity", Value: "voice"}, {Label: "เปิด/ปิด Welcome", Value: "welcome"},
	{Label: "เปิด/ปิด Roles", Value: "roles"}, {Label: "เปิด/ปิด Logs", Value: "logs"},
	{Label: "เปิด/ปิด Member logs", Value: "member_logs"}, {Label: "เปิด/ปิด Message logs", Value: "message_logs"},
	{Label: "Ticket · ต้องเก็บประวัติก่อนลบห้อง", Value: "ticket_transcripts"},
	{Label: "Ticket · อนุญาตลบห้องโดยไม่เก็บประวัติ", Value: "ticket_no_archive", Description: "ผู้ปิดต้องยืนยันการลบถาวรทุกครั้ง"},
}

func (h *handler) canSelect(guild, key string) bool {
	for _, item := range settings {
		if item.Value == key {
			return h.Store.GroupAllowed(guild, key) && (key != "ticket_no_archive" || h.Store.GroupAllowed(guild, "ticket_transcripts"))
		}
	}
	return false
}
