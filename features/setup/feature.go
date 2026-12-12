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

	if id != "setup_refresh" {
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
	configured := func(enabled bool, key string) string {
		if enabled {
			return "เปิดใน config"
		}
		return "ปิดใน config · ตั้ง `" + key + "=true`"
	}
	status := func(key string) string { return "กลุ่ม" + moduleStatus(modules[key]) }
	transcripts := h.Config.TicketTranscriptsEnabled || h.Config.MessageLogsEnabled
	lines := []string{
		"**Welcome** · " + status("welcome") + " · " + channelDisplay(welcome.Channel),
		"**Logs** · " + status("logs") + " · " + commonLogChannel(logs),
		"**Ticket** · " + status("tickets") + " · " + ticketDestination(logs),
		"**Roles** · " + status("roles") + " · " + configured(h.Config.RolesEnabled, "ROLES_ENABLED"),
		"",
		"**ต้อนรับสมาชิก** · " + configured(h.Config.WelcomeEnabled, "WELCOME_ENABLED"),
		"**Member logs** · " + configured(h.Config.MemberLogsEnabled, "MEMBER_LOGS_ENABLED"),
		"**Message logs** · " + configured(h.Config.MessageLogsEnabled, "MESSAGE_LOGS_ENABLED"),
		"**ประวัติ Ticket** · " + configured(transcripts, "TICKET_TRANSCRIPTS_ENABLED"),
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
				"• ใช้ `/module` เปิดกลุ่ม แล้วเลือกห้องด้านล่าง ระบบจะบันทึกทันที",
				"• ปรับข้อความด้วย `/welcome` ใช้ `{user}` และ `{server}` ได้",
				"• หากยังไม่ตั้งห้อง Ticket ประวัติจะส่งไปห้อง Logs ที่เลือก ควรตั้งห้อง Ticket ส่วนตัวก่อน",
				"• ใช้ `/roleconfig` อนุญาตยศให้สมาชิกเลือกด้วย `/role`",
			}, "\n")},
			{Name: "ตั้งค่าก่อนเปิดฟีเจอร์", Value: "เปิด Server Members Intent สำหรับ Welcome และ Member logs หรือ Message Content Intent สำหรับ Message logs และประวัติ Ticket ใน Developer Portal แล้วแก้ `.env` และเริ่มบอทใหม่"},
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
