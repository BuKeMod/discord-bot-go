package welcome

import (
	"context"
	"errors"
	"fmt"
	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/guildsettings"
	"personal-discord-bot/internal/storage"
)

type handler struct{ feature.Dependencies }

func New(d feature.Dependencies) feature.Module {
	h := &handler{d}
	admin := int64(discordgo.PermissionAdministrator)
	m := feature.Module{Name: "welcome", Group: "welcome", Descriptor: feature.Descriptor{ID: "welcome", Name: "ต้อนรับสมาชิก", Description: "เลือกห้องส่งข้อความเมื่อมีคนเข้าร่วม", Category: "Community", Keywords: []string{"welcome", "greeting", "member"}}, Settings: h, Health: h, Commands: []feature.Command{{Definition: &discordgo.ApplicationCommand{Name: "welcome", Description: "จัดการข้อความต้อนรับสมาชิกใหม่", DefaultMemberPermissions: &admin, Options: []*discordgo.ApplicationCommandOption{
		feature.Action("set", "disable", "show"),
		{Type: discordgo.ApplicationCommandOptionChannel, Name: "channel", Description: "ห้องที่ต้องการต้อนรับสมาชิก", ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText}},
		{Type: discordgo.ApplicationCommandOptionString, Name: "message", Description: "ใช้ {user} แทนสมาชิก และ {server} แทนชื่อเซิร์ฟเวอร์ สูงสุด 1,500 ตัวอักษร", MaxLength: 1500},
	}}, Execute: func(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
		return h.configure(ctx, s, i.GuildID, feature.Options(i))
	}}}}
	if d.Config.WelcomeEnabled || d.Config.MemberLogsEnabled {
		m.Intents = discordgo.IntentsGuildMembers
		welcomeGuild := d.Config.GuildID
		if d.Config.MultiGuild {
			welcomeGuild = ""
		}
		m.MemberAdd = Welcome(d.Store, welcomeGuild)
	}
	return m
}
func (h *handler) configure(ctx context.Context, s *discordgo.Session, guild string, o map[string]string) (string, error) {
	switch o["action"] {
	case "show":
		w, err := h.Store.Welcome(ctx, guild)
		state := "ยังไม่ได้เปิดรับข้อมูลสมาชิก"
		if h.Config.WelcomeEnabled || h.Config.MemberLogsEnabled {
			state = "เปิดรับข้อมูลสมาชิกแล้ว"
		}
		return fmt.Sprintf("%s\nห้อง · %s\nข้อความ · %s", state, featureutil.ChannelLabel(w.Channel), w.Message), err
	case "disable":
		err := h.Store.SetWelcome(ctx, guild, storage.Welcome{})
		if err == nil {
			feature.CurrentRegistry(ctx).InvalidateHealth(guild, "welcome")
		}
		return "ปิดการต้อนรับแล้ว", err
	case "set":
		if !h.Config.WelcomeEnabled && !h.Config.MemberLogsEnabled {
			return "ให้เจ้าของบอทเปิด Server Members Intent แล้วเริ่มบอทใหม่", nil
		}
		if o["channel"] == "" {
			return "กรุณาเลือกห้องต้อนรับ", nil
		}
		err := guildsettings.SetWelcome(ctx, h.Store, s, h.BotID, guild, o["channel"], o["message"])
		if errors.Is(err, guildsettings.ErrWelcomeChannel) {
			return "เลือกห้องข้อความ ในเซิร์ฟเวอร์นี้", nil
		}
		if errors.Is(err, guildsettings.ErrWelcomePermissions) {
			return "บอทต้องมี View Channel และ Send Messages ในห้องนี้", nil
		}
		if err == nil {
			feature.CurrentRegistry(ctx).InvalidateHealth(guild, "welcome")
		}
		return "บันทึกการต้อนรับแล้ว", err
	}
	return "กรุณาเลือกการทำงานอีกครั้ง", nil
}
