package logs_config

import (
	"context"
	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
	"strings"
)

var logKinds = []string{"all", "mod", "voice", "message", "member"}

func (h *handler) Render(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) error {
	if !isAdmin(i) || i.GuildID == "" {
		return logReply(s, i, "เฉพาะ Administrator ในเซิร์ฟเวอร์เท่านั้น")
	}
	chs, e := h.Store.AllLogChannels(ctx, i.GuildID)
	if e != nil {
		return e
	}
	names := map[string]string{"mod": "ดูแลสมาชิก", "voice": "เข้าออกห้องเสียง", "message": "แก้ไขหรือลบข้อความ", "member": "เข้าออกเซิร์ฟเวอร์"}
	lines := []string{"เลือกห้องเดียวสำหรับทุกประเภท หรือแยกห้องตามเหตุการณ์ การเลือกห้องไม่เปิดการเก็บข้อมูลสมาชิกหรือข้อความเพิ่ม"}
	rows := []discordgo.MessageComponent{}
	advanced := i.Type == discordgo.InteractionMessageComponent && i.MessageComponentData().CustomID == "settings:logs:more"
	for _, k := range logKinds {
		if k != "all" {
			lines = append(lines, names[k]+" · "+featureutil.ChannelLabel(chs[k]))
		}
		if (k == "all") == advanced {
			continue
		}
		label := "เลือกห้องสำหรับทุกประเภท"
		if advanced {
			label = "บันทึกห้องสำหรับ " + names[k]
		}
		rows = append(rows, featureutil.Row(discordgo.SelectMenu{MenuType: discordgo.ChannelSelectMenu, CustomID: "settings:logs:" + k, Placeholder: label, MinValues: ptr(1), MaxValues: 1, ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText}}))
	}
	nav := featureutil.Button("settings:logs:more", "แยกตามประเภท")
	if advanced {
		nav = featureutil.Button("settings:logs:home", "ย้อนกลับ")
	}
	actions := []discordgo.MessageComponent{nav, featureutil.Button("settings:logs:clear", "ล้างค่า"), featureutil.Button("setup_home", "หน้าหลัก")}
	if !h.Store.IsModuleEnabled(ctx, i.GuildID, "logs") {
		lines = append(lines, "ระบบบันทึกปิดอยู่")
		actions = append(actions, featureutil.Button("module_set:on:logs", "เปิดระบบบันทึก"))
	}
	return featureutil.Menu(s, i, "บันทึกเหตุการณ์", strings.Join(lines, "\n"), append(rows, featureutil.Row(actions...))...)
}
func (h *handler) Handle(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) error {
	if !isAdmin(i) || i.GuildID == "" || h.Store == nil {
		return logReply(s, i, "เฉพาะ Administrator ในเซิร์ฟเวอร์เท่านั้น")
	}
	k := strings.TrimPrefix(i.MessageComponentData().CustomID, "settings:logs:")
	back := featureutil.Button("settings:logs:home", "ยกเลิก")
	switch k {
	case "home", "more":
		return h.Render(ctx, s, i)
	case "clear":
		return featureutil.Menu(s, i, "ล้างห้องบันทึกทั้ง 4 ประเภท?", "ห้องและข้อความเดิมยังอยู่ การตั้งค่ารับเรื่องจะไม่เปลี่ยน", featureutil.Row(featureutil.Button("settings:logs:reset", "ยืนยันล้างค่า"), back))
	case "reset":
		if err := h.Store.DeleteLogChannel(ctx, i.GuildID, "all"); err != nil {
			return err
		}
		return h.Render(ctx, s, i)
	}
	v := i.MessageComponentData().Values
	confirmed := strings.HasPrefix(k, "confirm_")
	if confirmed {
		v = []string{strings.TrimPrefix(k, "confirm_")}
		k = "all"
	}
	ok := false
	for _, x := range logKinds {
		if k == x {
			ok = true
		}
	}
	if !ok || len(v) != 1 {
		return logReply(s, i, "ตัวเลือก Log ไม่ถูกต้อง")
	}
	c, e := s.Channel(v[0], discordgo.WithContext(ctx))
	if e != nil || c == nil || c.ID != v[0] || c.GuildID != i.GuildID || c.Type != discordgo.ChannelTypeGuildText {
		return logReply(s, i, "เลือกห้องข้อความในเซิร์ฟเวอร์นี้เท่านั้น")
	}
	allowed, e := featureutil.BotHasChannelPermissions(ctx, s, i.GuildID, h.BotID, c, discordgo.PermissionViewChannel|discordgo.PermissionSendMessages|discordgo.PermissionEmbedLinks)
	if e != nil {
		return e
	}
	if !allowed {
		return logReply(s, i, "ให้บอตดูห้อง ส่งข้อความ และฝังลิงก์ได้ก่อน")
	}
	if k == "all" && !confirmed {
		return featureutil.Menu(s, i, "ใช้ห้องเดียวสำหรับทุกประเภท?", "ห้อง · "+featureutil.ChannelLabel(c.ID)+"\nแทนที่ปลายทางเดิมทั้ง 4 ประเภท ตรวจให้แน่ใจว่าเฉพาะผู้ที่ควรอ่านบันทึกเท่านั้นที่เห็นห้องนี้", featureutil.Row(featureutil.Button("settings:logs:confirm_"+c.ID, "ยืนยันใช้ห้องนี้"), back))
	}
	if err := h.Store.SetLogChannel(ctx, i.GuildID, k, c.ID); err != nil {
		return err
	}
	return h.Render(ctx, s, i)
}
func (h *handler) Check(ctx context.Context, s *discordgo.Session, g string) feature.HealthReport {
	if h.Store == nil {
		return feature.HealthReport{State: "error", Detail: "อ่านข้อมูลไม่ได้"}
	}
	channels, e := h.Store.AllLogChannels(ctx, g)
	if e != nil {
		return feature.HealthReport{State: "error", Detail: "อ่านการตั้งค่าไม่ได้"}
	}
	configured := false
	checked := map[string]bool{}
	for _, k := range logKinds {
		if k != "all" && channels[k] != "" {
			configured = true
			id := channels[k]
			if s == nil {
				return feature.HealthReport{State: "error"}
			}
			if !checked[id] {
				checked[id] = true
				c, err := s.Channel(id, discordgo.WithContext(ctx))
				if err != nil {
					return feature.HealthReport{State: "error", Detail: "ตรวจห้องบันทึกไม่ได้ ลองโหลดใหม่"}
				}
				if c == nil || c.GuildID != g || c.Type != discordgo.ChannelTypeGuildText {
					return feature.HealthReport{State: "warning", Detail: "เลือกห้องบันทึกใหม่หรือซ่อมห้องที่ถูกลบ"}
				}
				if ok, e := featureutil.BotHasChannelPermissions(ctx, s, g, h.BotID, c, discordgo.PermissionViewChannel|discordgo.PermissionSendMessages|discordgo.PermissionEmbedLinks); e != nil {
					return feature.HealthReport{State: "error", Detail: "ตรวจสิทธิ์ไม่ได้ ลองโหลดใหม่"}
				} else if !ok {
					return feature.HealthReport{State: "degraded", Detail: "ให้บอตดูห้อง ส่งข้อความและฝังลิงก์ใน " + featureutil.ChannelLabel(id)}
				}
			}
		}
	}
	if !configured {
		return feature.HealthReport{State: "warning", Detail: "เลือกห้องสำหรับบันทึกเหตุการณ์"}
	}
	return feature.HealthReport{State: "ok", Detail: "ตั้งค่าห้องบันทึกแล้ว"}
}
func isAdmin(i *discordgo.InteractionCreate) bool {
	return i != nil && i.Member != nil && i.Member.Permissions&discordgo.PermissionAdministrator != 0
}
func ptr(v int) *int { return &v }
func logReply(s *discordgo.Session, i *discordgo.InteractionCreate, m string) error {
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: m, Flags: discordgo.MessageFlagsEphemeral}})
}
