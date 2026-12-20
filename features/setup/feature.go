package setup

import (
	"context"
	"strings"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	u "personal-discord-bot/internal/featureutil"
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
				Name: "setup", Description: "เริ่มตั้งค่าบอต เลือกสิ่งที่ต้องการให้บอตช่วย",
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
		AdminComponents:  true,
	}
}

func (h *handler) execute(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	if !isAdministrator(i) {
		return "⛔ เฉพาะผู้ดูแลระบบ (Administrator) เท่านั้นที่เปิดแผงตั้งค่าได้", nil
	}
	if i.GuildID == "" {
		return "คำสั่งนี้ใช้ได้ภายในเซิร์ฟเวอร์เท่านั้น", nil
	}
	feature.SetEmbed(ctx, &discordgo.MessageEmbed{Title: "อยากให้บอตช่วยอะไร?", Description: "เลือกเฉพาะสิ่งที่ต้องการได้เลย การเปิดดูเมนูยังไม่เปลี่ยนค่าใด ๆ", Color: 0x5865F2})
	actions := []discordgo.MessageComponent{}
	for _, item := range []struct{ group, id, label string }{{"tickets", "settings:ticket:start", "รับเรื่องจากสมาชิก"}, {"welcome", "settings:welcome:home", "ต้อนรับสมาชิกใหม่"}, {"logs", "settings:logs:home", "บันทึกเหตุการณ์"}} {
		if h.Store == nil || h.Store.GroupAllowed(i.GuildID, item.group) {
			b := u.Button(item.id, item.label)
			b.Style = discordgo.PrimaryButton
			actions = append(actions, b)
		}
	}
	rows := []discordgo.MessageComponent{}
	if len(actions) > 0 {
		rows = append(rows, u.Row(actions...))
	}
	feature.SetComponents(ctx, append(rows, u.Row(u.Button("setup_doctor", "ตรวจความพร้อม"), u.Button("setup_module", "เปิดหรือปิดระบบ")), u.Row(u.Button("setup_settings", "ตั้งค่าเพิ่มเติม"), u.Button("setup_repair", "ซ่อมห้องหรือยศที่ถูกลบ"))))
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
	if name, ok := map[string]string{"setup_home": "setup", "setup_doctor": "doctor", "setup_module": "module", "setup_settings": "settings", "setup_repair": "repair"}[id]; ok {
		return true, u.Navigate(ctx, s, i, name, 0)
	}
	if !strings.HasPrefix(id, "setup_repair_") {
		return true, respond(s, i, "การตั้งค่านี้ถูกย้ายแล้ว ใช้ `/settings`")
	}
	return true, h.handleRepairComponent(ctx, s, i, id)
}
func isAdministrator(i *discordgo.InteractionCreate) bool {
	return i != nil && i.Member != nil && i.Member.Permissions&discordgo.PermissionAdministrator != 0
}

func intPtr(value int) *int { return &value }

func isTextChannel(channelType discordgo.ChannelType) bool {
	return channelType == discordgo.ChannelTypeGuildText || channelType == discordgo.ChannelTypeGuildNews
}

func respond(s *discordgo.Session, i *discordgo.InteractionCreate, message string) error {
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Content: message, Flags: discordgo.MessageFlagsEphemeral},
	})
}
