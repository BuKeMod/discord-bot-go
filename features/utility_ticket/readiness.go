package utility_ticket

import (
	"context"
	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	u "personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/storage"
)

// Only explicit, mutually exclusive flags select a close mode. The legacy
// archive_policy column alone is also populated for untouched servers.
func (h *handler) closeReadiness(ctx context.Context, s *discordgo.Session, g string, c storage.TicketConfig, source string) (bool, string) {
	remove, report := h.closeReport(ctx, s, g, c, source)
	return remove, report.Detail
}

func (h *handler) closeReport(ctx context.Context, s *discordgo.Session, g string, c storage.TicketConfig, source string) (bool, feature.HealthReport) {
	m, err := h.Store.GetGuildModules(ctx, g)
	if err != nil {
		return false, feature.HealthReport{State: "Unknown", Detail: "อ่านการตั้งค่าไม่ได้ กรุณาตรวจอีกครั้ง"}
	}
	if !m["tickets"] {
		return false, feature.HealthReport{State: "warning", Detail: "เปิดระบบรับเรื่องก่อน"}
	}
	if c.ArchivePolicy == "unconfigured" || c.ArchivePolicy == "" {
		return false, feature.HealthReport{State: "warning", Detail: "เลือกวิธีปิดคำขอก่อนเปิดรับเรื่อง"}
	}
	allowed, policyErr := h.Store.ArchivePolicyAllowed(ctx, g, c.ArchivePolicy)
	if policyErr != nil {
		return false, feature.HealthReport{State: "Unknown", Detail: "ตรวจนโยบายเก็บประวัติไม่ได้"}
	}
	if !allowed {
		return false, feature.HealthReport{State: "warning", Detail: "วิธีปิดที่เลือกถูกจำกัดโดยเจ้าของบอต กรุณาเลือกวิธีที่อนุญาต"}
	}
	switch c.ArchivePolicy {
	case "no_archive":
		return true, feature.HealthReport{}
	case "dm":
		if !h.Config.HasMessageContent() {
			return false, feature.HealthReport{State: "Missing Permissions", Detail: missingContentIntent}
		}
		return false, feature.HealthReport{}
	case "channel":
	default:
		return false, feature.HealthReport{State: "warning", Detail: "เลือกวิธีปิดคำขอใหม่"}
	}
	if !h.Config.HasMessageContent() {
		return false, feature.HealthReport{State: "Missing Permissions", Detail: missingContentIntent}
	}
	target := c.TranscriptChannelID
	if target == "" {
		return false, feature.HealthReport{State: "warning", Detail: "เลือกห้องส่วนตัวสำหรับเก็บบทสนทนา"}
	}
	if s == nil {
		return false, feature.HealthReport{State: "Unknown", Detail: "ยังตรวจสิทธิ์ห้องเก็บประวัติไม่ได้"}
	}
	if source != "" {
		ticket, e := h.Store.GetTicket(ctx, source)
		if e != nil || ticket == nil || ticket.Guild != g || !h.archiveChannelAllowed(ctx, s, ticket, target) {
			return false, feature.HealthReport{State: "warning", Detail: "ตรวจห้องเก็บประวัติและสิทธิ์ของผู้ที่อ่านบทสนทนาได้"}
		}
	}
	return false, h.archiveReport(ctx, s, g, c)
}

func (h *handler) archiveIssue(ctx context.Context, s *discordgo.Session, g string, c storage.TicketConfig) string {
	return h.archiveReport(ctx, s, g, c).Detail
}

func (h *handler) archiveReport(ctx context.Context, s *discordgo.Session, g string, c storage.TicketConfig) feature.HealthReport {
	id := c.TranscriptChannelID
	other, err := h.Store.GetTicket(ctx, id)
	if err != nil {
		return feature.HealthReport{State: "Unknown", Detail: "ตรวจห้องเก็บประวัติไม่ได้ ลองโหลดใหม่"}
	}
	if other != nil || id == c.PanelChannelID {
		return feature.HealthReport{State: "warning", Detail: "แยกห้องเก็บประวัติออกจากห้องรับเรื่องและห้องสนทนา"}
	}
	ch, err := s.Channel(id, discordgo.WithContext(ctx))
	if err != nil {
		return feature.HealthReport{State: "Unknown", Detail: "ตรวจห้องเก็บประวัติไม่ได้ ลองโหลดใหม่"}
	}
	if !ticketTextChannel(ch, id, g) || ch.NSFW {
		return feature.HealthReport{State: "warning", Detail: "เลือกห้องเก็บประวัติที่เข้าถึงได้ในเซิร์ฟเวอร์นี้"}
	}
	private := false
	const view = discordgo.PermissionViewChannel
	for _, ow := range ch.PermissionOverwrites {
		if ow == nil {
			return feature.HealthReport{State: "Unknown", Detail: "ตรวจสิทธิ์ห้องเก็บประวัติไม่ได้"}
		}
		if ow.Type == discordgo.PermissionOverwriteTypeRole && ow.ID == g {
			private = ow.Deny&view != 0 && ow.Allow&view == 0
			continue
		}
		if ow.Allow&view != 0 && !(ow.Type == discordgo.PermissionOverwriteTypeMember && ow.ID == h.BotID) && !(ow.Type == discordgo.PermissionOverwriteTypeRole && ow.ID == c.SupportRoleID) {
			return feature.HealthReport{State: "Missing Permissions", Detail: "ห้องเก็บประวัติมีคนอื่นเข้าถึงได้ กรุณาจำกัดสิทธิ์ก่อน"}
		}
	}
	if !private {
		return feature.HealthReport{State: "Missing Permissions", Detail: "ปิดสิทธิ์ดูห้องเก็บประวัติของ @everyone"}
	}
	ok, e := u.BotHasChannelPermissions(ctx, s, g, h.BotID, ch, view|discordgo.PermissionSendMessages|discordgo.PermissionAttachFiles)
	if e != nil {
		return feature.HealthReport{State: "Unknown", Detail: "ตรวจสิทธิ์ห้องเก็บประวัติไม่ได้ ลองโหลดใหม่"}
	}
	if !ok {
		return feature.HealthReport{State: "Missing Permissions", Detail: "ให้บอตดูห้อง ส่งข้อความ และแนบไฟล์ใน " + u.ChannelLabel(id)}
	}
	return feature.HealthReport{}
}

func (h *handler) checkClose(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (bool, string) {
	c, err := h.Store.GetTicketConfig(ctx, i.GuildID)
	if err != nil {
		return false, "ตรวจการตั้งค่าไม่ได้ กรุณาลองอีกครั้ง"
	}
	remove, issue := h.closeReadiness(ctx, s, i.GuildID, c, i.ChannelID)
	if issue != "" {
		return false, issue
	}
	ch, err := s.Channel(i.ChannelID, discordgo.WithContext(ctx))
	if err != nil || !ticketTextChannel(ch, i.ChannelID, i.GuildID) {
		return false, "ตรวจห้องสนทนาไม่ได้"
	}
	required := int64(discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory)
	if remove {
		required = discordgo.PermissionManageChannels
	} else if ch.NSFW {
		return false, "บันทึกประวัติห้องจำกัดอายุไม่ได้"
	}
	if ok, e := u.BotHasChannelPermissions(ctx, s, i.GuildID, h.BotID, ch, required); e != nil || !ok {
		if remove {
			return false, "ให้บอตจัดการช่องนี้ได้ก่อน"
		}
		return false, "ให้บอตดูห้องและอ่านประวัติข้อความได้ก่อน"
	}
	return remove, ""
}
func blocked(i *discordgo.InteractionCreate, issue string) (string, []discordgo.MessageComponent) {
	if !ticketAdmin(i) {
		return "กรุณาแจ้งผู้ดูแลให้ตรวจระบบรับเรื่อง ห้องและข้อความเดิมยังอยู่", nil
	}
	return issue + " ห้องและข้อความเดิมยังอยู่", []discordgo.MessageComponent{u.Row(u.Button("settings:ticket:start", "แก้การตั้งค่า"), u.Button("setup_doctor", "ตรวจอีกครั้ง"))}
}

const missingContentIntent = "ให้เจ้าของบอตเปิดสิทธิ์อ่านเนื้อหาข้อความ (Message Content Intent) แล้วเริ่มบอตใหม่"

func (h *handler) Check(ctx context.Context, s *discordgo.Session, g string) feature.HealthReport {
	if h.Store == nil {
		return feature.HealthReport{State: "error", Detail: "ยังอ่านข้อมูลไม่ได้"}
	}
	c, err := h.Store.GetTicketConfig(ctx, g)
	if err != nil {
		return feature.HealthReport{State: "error", Detail: "อ่านการตั้งค่ารับเรื่องไม่ได้"}
	}
	if _, report := h.closeReport(ctx, s, g, c, ""); report.Detail != "" {
		return report
	}
	if c.PanelChannelID == "" {
		return feature.HealthReport{State: "warning", Detail: "เลือกห้องที่สมาชิกจะกดขอความช่วยเหลือ"}
	}
	if s == nil {
		return feature.HealthReport{State: "error", Detail: "ยังตรวจสิทธิ์ไม่ได้ ลองโหลดใหม่"}
	}
	if issue := h.openIssue(ctx, s, g, c); issue != "" {
		return feature.HealthReport{State: "degraded", Detail: issue}
	}
	if issue := h.panelIssue(ctx, s, g, c.PanelChannelID, true); issue != "" {
		return feature.HealthReport{State: "degraded", Detail: issue}
	}
	found, issue := h.findPanel(ctx, s, c.PanelChannelID)
	if issue != "" {
		return feature.HealthReport{State: "error", Detail: issue}
	}
	if !found {
		return feature.HealthReport{State: "warning", Detail: "ยังไม่พบปุ่มขอความช่วยเหลือในห้องที่เลือก"}
	}
	return feature.HealthReport{State: "ok", Detail: "ตั้งค่าการเปิดและปิดคำขอแล้ว"}
}
func (h *handler) panelIssue(ctx context.Context, s *discordgo.Session, g, id string, checkAudience bool) string {
	ch, err := s.Channel(id, discordgo.WithContext(ctx))
	if err != nil || !ticketTextChannel(ch, id, g) || ch.NSFW {
		return "เลือกห้องข้อความสำหรับวางปุ่มขอความช่วยเหลือ"
	}
	if t, e := h.Store.GetTicket(ctx, id); e != nil || t != nil {
		return "ห้องสนทนาส่วนตัวใช้เป็นจุดรับเรื่องไม่ได้"
	}
	roles, err := s.GuildRoles(g, discordgo.WithContext(ctx))
	if err != nil {
		return "ตรวจสิทธิ์ห้องรับเรื่องไม่ได้"
	}
	const read = discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory
	if checkAudience && u.ChannelPermissions(g, "", nil, roles, ch)&read != read {
		return "สมาชิกทั่วไปไม่เห็นปุ่ม ตรวจสิทธิ์ดูห้องและอ่านประวัติ หรือเลือกห้องอื่น"
	}
	bot, err := s.GuildMember(g, h.BotID, discordgo.WithContext(ctx))
	const required = read | discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks
	if err != nil || bot == nil || u.ChannelPermissions(g, h.BotID, bot.Roles, roles, ch)&required != required {
		return "ให้บอตมองเห็นห้อง อ่านประวัติ ส่งข้อความ และฝังลิงก์ในห้องรับเรื่อง"
	}
	return ""
}

func (h *handler) openIssue(ctx context.Context, s *discordgo.Session, g string, c storage.TicketConfig) string {
	var parent *discordgo.Channel
	if c.CategoryID != "" {
		ch, err := s.Channel(c.CategoryID, discordgo.WithContext(ctx))
		if err != nil || ch == nil || ch.ID != c.CategoryID || ch.GuildID != g || ch.Type != discordgo.ChannelTypeGuildCategory {
			return "เลือกหมวดห้องสนทนาใหม่หรือล้างค่าหมวด"
		}
		parent = ch
	}
	bot, e := s.GuildMember(g, h.BotID, discordgo.WithContext(ctx))
	if e != nil || bot == nil {
		return "ตรวจสิทธิ์บอตไม่ได้"
	}
	roles, e := s.GuildRoles(g, discordgo.WithContext(ctx))
	if e != nil {
		return "ตรวจยศทีมช่วยเหลือไม่ได้"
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
	const required = discordgo.PermissionManageChannels | discordgo.PermissionManageRoles | discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory | discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks | discordgo.PermissionAttachFiles
	if u.ChannelPermissions(g, h.BotID, bot.Roles, roles, parent)&required != required {
		return "ให้บอตจัดการห้องและสิทธิ์ อ่านประวัติ ส่งข้อความ ฝังลิงก์ และแนบไฟล์ในหมวดที่เลือกได้ก่อน"
	}
	return ""
}
