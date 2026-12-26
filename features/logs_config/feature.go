package logs_config

import (
	"context"
	"fmt"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/storage"
)

type handler struct{ feature.Dependencies }

func New(d feature.Dependencies) feature.Module {
	h := &handler{d}
	admin := int64(discordgo.PermissionAdministrator)

	return feature.Module{
		Name: "Logs_config", Group: "logs", Descriptor: feature.Descriptor{ID: "logs", Name: "บันทึกเหตุการณ์", Description: "เลือกห้องรับประวัติกิจกรรมในเซิร์ฟเวอร์", Category: "Administration", Keywords: []string{"logs", "audit", "voice", "member", "message"}}, Settings: h, Health: h,
		Commands: []feature.Command{
			{
				Definition: &discordgo.ApplicationCommand{
					Name:                     "logconfig",
					Description:              "ตั้งค่าห้องบันทึกเหตุการณ์ในเซิร์ฟเวอร์",
					DefaultMemberPermissions: &admin,
					Options: []*discordgo.ApplicationCommandOption{
						feature.Action("set", "disable", "show"),
						{
							Type:        discordgo.ApplicationCommandOptionString,
							Name:        "type",
							Description: "ประเภทเหตุการณ์ที่ต้องการบันทึก",
							Required:    false,
							Choices: []*discordgo.ApplicationCommandOptionChoice{
								{Name: "ทุกประเภท ยกเว้นระบบรับเรื่อง", Value: "all"},
								{Name: "การดูแลสมาชิก", Value: "mod"},
								{Name: "เข้า ออก หรือย้ายห้องเสียง", Value: "voice"},
								{Name: "การลบและแก้ไขข้อความ", Value: "message"},
								{Name: "สมาชิกเข้า ออก หรือเปลี่ยนข้อมูล", Value: "member"},
							},
						},
						{
							Type:         discordgo.ApplicationCommandOptionChannel,
							Name:         "channel",
							Description:  "ห้องสำหรับส่งบันทึก",
							Required:     false,
							ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText},
						},
					},
				},
				Execute: func(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
					return h.configure(ctx, s, i.GuildID, i)
				},
			},
			{
				Definition: &discordgo.ApplicationCommand{
					Name: "adminlog", Description: "ตั้งค่าห้อง Admin Log ส่วนตัวและ Staff Role ที่อ่านได้", DefaultMemberPermissions: &admin,
					Options: []*discordgo.ApplicationCommandOption{
						feature.Action("show", "set", "disable"),
						{Type: discordgo.ApplicationCommandOptionChannel, Name: "channel", Description: "ห้อง Admin Log ส่วนตัว", ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText}},
						{Type: discordgo.ApplicationCommandOptionRole, Name: "staff_role", Description: "ยศที่อ่าน Admin Log ได้ แต่ตั้งค่าหรือกู้คืนไม่ได้"},
					},
				},
				Execute: h.configureAdminLog,
			},
		},
	}
}

func (h *handler) configure(ctx context.Context, s *discordgo.Session, guild string, i *discordgo.InteractionCreate) (string, error) {
	action := featureutil.String(i, "action", "show")
	logType := featureutil.String(i, "type", "all")
	if logType == "ticket" {
		return "ตั้งค่าประวัติคำขอได้ที่ `/settings`", nil
	}

	switch action {
	case "show":
		channels, err := h.Store.AllLogChannels(ctx, guild)
		if err != nil {
			return "", err
		}

		formatCh := func(t string) string {
			if chID, ok := channels[t]; ok && chID != "" {
				return fmt.Sprintf("<#%s>", chID)
			}
			return "`ไม่ได้ตั้งค่า (ปิดใช้งาน)`"
		}

		return fmt.Sprintf("📋 **การตั้งค่าช่องบันทึก Log ปัจจุบัน**:\n• 🛡️ **ดูแลสมาชิก**: %s\n• 🔊 **ห้องเสียง**: %s\n• 💬 **ข้อความ**: %s\n• 👤 **สมาชิก**: %s",
			formatCh("mod"), formatCh("voice"), formatCh("message"), formatCh("member")), nil

	case "disable":
		if err := h.Store.DeleteLogChannel(ctx, guild, logType); err != nil {
			return "", err
		}
		feature.CurrentRegistry(ctx).InvalidateHealth(guild, "logs")
		if logType == "all" {
			return "ปิดการส่ง Log ทุกประเภทเรียบร้อยแล้ว", nil
		}
		return fmt.Sprintf("ปิดการส่ง Log สำหรับ **%s** เรียบร้อยแล้ว", logType), nil

	case "set":
		chID := featureutil.String(i, "channel", "")
		if chID == "" {
			return "โปรดระบุห้อง (channel) ที่ต้องการให้ส่ง Log", nil
		}
		ch, err := s.Channel(chID, discordgo.WithContext(ctx))
		if err != nil {
			return "", err
		}
		if ch.GuildID != guild || ch.Type != discordgo.ChannelTypeGuildText {
			return "โปรดเลือก ห้องข้อความ ภายในเซิร์ฟเวอร์นี้", nil
		}

		needed := int64(discordgo.PermissionViewChannel | discordgo.PermissionSendMessages | discordgo.PermissionEmbedLinks)
		ok, err := featureutil.BotHasChannelPermissions(ctx, s, guild, h.BotID, ch, needed)
		if err != nil {
			return "", err
		}
		if !ok {
			return "บอทต้องการสิทธิ์ View Channel, Send Messages และ Embed Links ในห้องนั้นเพื่อส่ง Log", nil
		}

		if err := h.Store.SetLogChannel(ctx, guild, logType, ch.ID); err != nil {
			return "", err
		}
		feature.CurrentRegistry(ctx).InvalidateHealth(guild, "logs")
		if logType == "all" {
			return fmt.Sprintf("ตั้งค่าช่องบันทึก Log ทั่วไปเป็น <#%s> สำเร็จ", ch.ID), nil
		}
		return fmt.Sprintf("ตั้งค่าช่องบันทึก Log สำหรับ **%s** เป็น <#%s> สำเร็จ", logType, ch.ID), nil

	default:
		return "คำสั่งไม่ถูกต้อง", nil
	}
}

func (h *handler) configureAdminLog(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	if !isAdmin(i) {
		return "เฉพาะ Administrator เท่านั้น", nil
	}
	if i.GuildID == "" || h.Store == nil {
		return "คำสั่งนี้ใช้ได้ในเซิร์ฟเวอร์ที่ฐานข้อมูลพร้อมใช้งานเท่านั้น", nil
	}
	action := featureutil.String(i, "action", "show")
	switch action {
	case "show":
		cfg, err := h.Store.GetAdminLogConfig(ctx, i.GuildID)
		if err != nil {
			return "", err
		}
		if cfg.ChannelID == "" {
			return "ยังไม่ได้ตั้งค่า Admin Log", nil
		}
		staff := "ไม่มี (อ่านได้เฉพาะ Administrator)"
		if cfg.StaffRoleID != "" {
			staff = "`" + cfg.StaffRoleID + "`"
		}
		return fmt.Sprintf("Admin Log: <#%s>\nStaff Role อ่านได้: %s", cfg.ChannelID, staff), nil
	case "disable":
		if err := h.Store.DeleteAdminLogConfig(ctx, i.GuildID); err != nil {
			return "", err
		}
		return "ปิด Admin Log แล้ว", nil
	case "set":
		channelID := featureutil.String(i, "channel", "")
		if channelID == "" {
			return "โปรดระบุห้อง Admin Log", nil
		}
		staffRole := featureutil.String(i, "staff_role", "")
		cfg := storage.AdminLogConfig{ChannelID: channelID, StaffRoleID: staffRole}
		if _, err := VerifyAdminLogDestination(ctx, s, i.GuildID, h.BotID, cfg); err != nil {
			return "ไม่สามารถยืนยันห้องส่วนตัวและกลุ่มผู้เข้าถึง Admin Log ได้", nil
		}
		if err := h.Store.SetAdminLogConfig(ctx, i.GuildID, cfg); err != nil {
			return "", err
		}
		return "ตั้งค่า Admin Log แล้ว", nil
	default:
		return "คำสั่งไม่ถูกต้อง", nil
	}
}
