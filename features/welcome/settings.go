package welcome

import (
	"context"
	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/storage"
)

func (h *handler) Render(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) error {
	if !admin(i) || i.GuildID == "" {
		return welcomeReply(s, i, "เฉพาะ Administrator ในเซิร์ฟเวอร์เท่านั้น")
	}
	w, e := h.Store.Welcome(ctx, i.GuildID)
	if e != nil {
		return e
	}
	row := discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{MenuType: discordgo.ChannelSelectMenu, CustomID: "settings:welcome:channel", Placeholder: "เลือกห้องเพื่อบันทึกข้อความต้อนรับ", MinValues: ip(1), MaxValues: 1, ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText}}}}
	desc := "ห้องต้อนรับ · " + featureutil.ChannelLabel(w.Channel) + "\nเลือกห้องเดียว บอตจะใช้ข้อความต้อนรับเดิมหรือสร้างข้อความเริ่มต้นให้"
	if !h.Config.WelcomeEnabled && !h.Config.MemberLogsEnabled {
		desc += "\nยังส่งไม่ได้ ให้เจ้าของบอตเปิดการรับข้อมูลสมาชิก (Server Members Intent) แล้วเริ่มบอตใหม่"
	}
	actions := []discordgo.MessageComponent{featureutil.Button("settings:welcome:clear", "ล้างค่า"), featureutil.Button("setup_home", "หน้าหลัก")}
	if !h.Store.IsModuleEnabled(ctx, i.GuildID, "welcome") {
		desc += "\nระบบต้อนรับปิดอยู่"
		actions = append(actions, featureutil.Button("module_set:on:welcome", "เปิดระบบต้อนรับ"))
	}
	return featureutil.Menu(s, i, "ต้อนรับสมาชิกใหม่", desc, row, featureutil.Row(actions...))
}
func (h *handler) Handle(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) error {
	if !admin(i) || i.GuildID == "" || h.Store == nil {
		return welcomeReply(s, i, "เฉพาะ Administrator ในเซิร์ฟเวอร์เท่านั้น")
	}
	switch i.MessageComponentData().CustomID {
	case "settings:welcome:home":
		return h.Render(ctx, s, i)
	case "settings:welcome:clear":
		return featureutil.Menu(s, i, "ล้างการต้อนรับ?", "หยุดส่งข้อความและล้างข้อความที่ตั้งไว้ ห้องเดิมยังอยู่", featureutil.Row(featureutil.Button("settings:welcome:reset", "ยืนยันล้างค่า"), featureutil.Button("settings:welcome:home", "ยกเลิก")))
	case "settings:welcome:reset":
		if err := h.Store.SetWelcome(ctx, i.GuildID, storage.Welcome{}); err != nil {
			return err
		}
		return h.Render(ctx, s, i)
	}
	v := i.MessageComponentData().Values
	if i.MessageComponentData().CustomID != "settings:welcome:channel" || len(v) != 1 {
		return welcomeReply(s, i, "ตัวเลือกไม่ถูกต้อง")
	}
	c, e := s.Channel(v[0], discordgo.WithContext(ctx))
	if e != nil || c == nil || c.ID != v[0] || c.GuildID != i.GuildID || c.Type != discordgo.ChannelTypeGuildText {
		return welcomeReply(s, i, "เลือกห้องข้อความในเซิร์ฟเวอร์นี้เท่านั้น")
	}
	ok, e := featureutil.BotHasChannelPermissions(ctx, s, i.GuildID, h.BotID, c, discordgo.PermissionViewChannel|discordgo.PermissionSendMessages)
	if e != nil {
		return e
	}
	if !ok {
		return welcomeReply(s, i, "ให้บอตดูห้องและส่งข้อความได้ก่อน")
	}
	w, e := h.Store.Welcome(ctx, i.GuildID)
	if e != nil {
		return e
	}
	if w.Message == "" {
		w.Message = "ยินดีต้อนรับ {user} เข้าสู่ {server}!"
	}
	w.Channel = c.ID
	if err := h.Store.SetWelcome(ctx, i.GuildID, w); err != nil {
		return err
	}
	return h.Render(ctx, s, i)
}
func (h *handler) Check(ctx context.Context, s *discordgo.Session, g string) feature.HealthReport {
	if h.Store == nil {
		return feature.HealthReport{State: "error", Detail: "ยังอ่านข้อมูลไม่ได้"}
	}
	w, e := h.Store.Welcome(ctx, g)
	if e != nil {
		return feature.HealthReport{State: "error", Detail: "อ่านการตั้งค่าต้อนรับไม่ได้"}
	}
	if !h.Config.WelcomeEnabled && !h.Config.MemberLogsEnabled {
		return feature.HealthReport{State: "warning", Detail: "ให้เจ้าของบอตเปิดการรับข้อมูลสมาชิกก่อน"}
	}
	if w.Channel == "" {
		return feature.HealthReport{State: "warning", Detail: "เลือกห้องต้อนรับสมาชิก"}
	}
	if s != nil {
		ch, err := s.Channel(w.Channel, discordgo.WithContext(ctx))
		if err != nil || ch == nil || ch.GuildID != g || ch.Type != discordgo.ChannelTypeGuildText {
			return feature.HealthReport{State: "degraded", Detail: "เลือกห้องต้อนรับใหม่"}
		}
		if ok, e := featureutil.BotHasChannelPermissions(ctx, s, g, h.BotID, ch, discordgo.PermissionViewChannel|discordgo.PermissionSendMessages); e != nil || !ok {
			return feature.HealthReport{State: "degraded", Detail: "ให้บอตดูห้องและส่งข้อความได้"}
		}
	}
	return feature.HealthReport{State: "ok", Detail: "ส่งข้อความที่ " + featureutil.ChannelLabel(w.Channel)}
}
func admin(i *discordgo.InteractionCreate) bool {
	return i != nil && i.Member != nil && i.Member.Permissions&discordgo.PermissionAdministrator != 0
}
func ip(v int) *int { return &v }
func welcomeReply(s *discordgo.Session, i *discordgo.InteractionCreate, m string) error {
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: m, Flags: discordgo.MessageFlagsEphemeral}})
}
