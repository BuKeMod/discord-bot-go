package admin_module

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/guildmodule"
	"personal-discord-bot/internal/storage"
)

type handler struct {
	feature.Dependencies
}

func New(d feature.Dependencies) feature.Module {
	h := &handler{d}
	adminPerm := int64(discordgo.PermissionAdministrator)

	return feature.Module{
		Name:          "Admin_module",
		Group:         "moderation",
		AlwaysEnabled: true,
		Commands: []feature.Command{
			{
				Definition: &discordgo.ApplicationCommand{
					Name:                     "module",
					Description:              "จัดการเปิด/ปิดโมดูลของบอทในเซิร์ฟเวอร์นี้ (สำหรับผู้ดูแลระบบ)",
					DefaultMemberPermissions: &adminPerm,
				},
				Execute: h.executeModule,
			},
		},
		ComponentHandler: h.handleComponent,
		ComponentPrefix:  "module_",
	}
}

func (h *handler) executeModule(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	if h.Store == nil {
		return "ระบบฐานข้อมูลไม่พร้อมใช้งาน ไม่สามารถเปิด/ปิดโมดูลได้", nil
	}

	guildName := "เซิร์ฟเวอร์นี้"
	if s.State != nil {
		if g, err := s.State.Guild(i.GuildID); err == nil && g != nil {
			guildName = g.Name
		}
	}

	embed, components, err := buildControlPanel(ctx, h.Store, i.GuildID, guildName)
	if err != nil {
		return "", err
	}

	feature.SetEmbed(ctx, embed)
	feature.SetComponents(ctx, components)
	return "", nil
}

func (h *handler) handleComponent(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (bool, error) {
	customID := i.MessageComponentData().CustomID
	if !strings.HasPrefix(customID, "module_") {
		return false, nil
	}

	// Security check: Only administrator can toggle modules
	if i.Member == nil || i.Member.Permissions&discordgo.PermissionAdministrator == 0 {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "⛔ เฉพาะผู้ดูแลระบบ (Administrator) เท่านั้นที่มีสิทธิ์เปลี่ยนการตั้งค่าโมดูล",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return true, nil
	}

	if h.Store == nil {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "⚠️ ฐานข้อมูลไม่พร้อมใช้งานในขณะนี้",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return true, nil
	}

	switch customID {
	case "module_toggle_select":
		values := i.MessageComponentData().Values
		if len(values) > 0 {
			if !h.Store.GroupAllowed(i.GuildID, values[0]) {
				return true, s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: "เจ้าของบอทจำกัดฟีเจอร์นี้ในเซิร์ฟเวอร์นี้", Flags: discordgo.MessageFlagsEphemeral}})
			}
			if _, ok := moduleOption(values[0]); !ok {
				return true, respondModuleFailure(s, i)
			}
			enabled, err := h.Store.ToggleModuleEnabled(ctx, i.GuildID, values[0])
			if err != nil {
				slog.Warn("module setting operation failed", "operation", "toggle", "guild", i.GuildID)
				return true, respondModuleFailure(s, i)
			}
			if !enabled {
				feature.NotifyGroupDisabled(ctx, i.GuildID, values[0])
			}
		}
	case "module_action_enable_all":
		if err := h.Store.SetGuildModulesEnabled(ctx, i.GuildID, true); err != nil {
			slog.Warn("module setting operation failed", "operation", "enable_all", "guild", i.GuildID)
			return true, respondModuleFailure(s, i)
		}
	case "module_action_disable_all":
		if err := h.Store.SetGuildModulesEnabled(ctx, i.GuildID, false); err != nil {
			slog.Warn("module setting operation failed", "operation", "disable_all", "guild", i.GuildID)
			return true, respondModuleFailure(s, i)
		}
		feature.NotifyGroupDisabled(ctx, i.GuildID, "")
	case "module_action_refresh":
		// Just re-fetch and re-render
	}

	guildName := "เซิร์ฟเวอร์นี้"
	if s.State != nil {
		if g, err := s.State.Guild(i.GuildID); err == nil && g != nil {
			guildName = g.Name
		}
	}

	embed, components, err := buildControlPanel(ctx, h.Store, i.GuildID, guildName)
	if err != nil {
		return true, s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: "อ่านสถานะล่าสุดไม่ได้ กรุณากดรีเฟรช", Flags: discordgo.MessageFlagsEphemeral}})
	}

	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		},
	})
	return true, nil
}

func respondModuleFailure(s *discordgo.Session, i *discordgo.InteractionCreate) error {
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "⚠️ บันทึกการตั้งค่าไม่สำเร็จ กรุณาลองอีกครั้ง",
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

func buildControlPanel(ctx context.Context, store *storage.Store, guildID, guildName string) (*discordgo.MessageEmbed, []discordgo.MessageComponent, error) {
	modules, err := store.GetGuildModules(ctx, guildID)
	if err != nil {
		return nil, nil, err
	}

	var statusLines []string
	var selectOptions []discordgo.SelectMenuOption

	for _, item := range moduleOptions() {
		if !store.GroupAllowed(guildID, item.Key) {
			statusLines = append(statusLines, "• 🔒 **"+item.Name+"** จำกัดโดยเจ้าของบอท")
			continue
		}
		enabled := modules[item.Key]
		statusEmoji := "🔴 ปิดใช้งาน"
		actionLabel := "[ปิดอยู่ ➔ คลิกเพื่อเปิด]"
		if enabled {
			statusEmoji = "🟢 เปิดใช้งาน"
			actionLabel = "[เปิดอยู่ ➔ คลิกเพื่อปิด]"
		}
		statusLines = append(statusLines, fmt.Sprintf("• %s **%s**: %s", item.Emoji, item.Name, statusEmoji))

		selectOptions = append(selectOptions, discordgo.SelectMenuOption{
			Label:       fmt.Sprintf("%s %s %s", item.Emoji, item.Name, actionLabel),
			Value:       item.Key,
			Description: item.Description,
		})
	}

	embed := &discordgo.MessageEmbed{
		Title: fmt.Sprintf("🎛️ แผงควบคุมโมดูล (Module Control Panel) — %s", guildName),
		Color: 0x5865F2,
		Description: "เลือกโมดูลจาก **เมนูดรอปดาวน์ด้านล่าง** เพื่อสลับเปิดหรือปิดการใช้งานในเซิร์ฟเวอร์นี้ทันที\n" +
			"*(เมื่อปิดโมดูล คำสั่งและระบบเบื้องหลังของโมดูลนั้นจะหยุดทำงานเฉพาะในเซิร์ฟเวอร์นี้)*\n\n" +
			strings.Join(statusLines, "\n"),
		Footer: &discordgo.MessageEmbedFooter{
			Text: "เฉพาะ Administrator เท่านั้นที่มีสิทธิ์เปลี่ยนการตั้งค่าโมดูล",
		},
		Timestamp: time.Now().Format(time.RFC3339),
	}

	components := []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.SelectMenu{
					CustomID:    "module_toggle_select",
					Placeholder: "🔘 เลือกโมดูลที่ต้องการ สลับเปิด/ปิด (Toggle)...",
					MinValues:   &[]int{1}[0],
					MaxValues:   1,
					Options:     selectOptions,
				},
			},
		},
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    "เปิดทั้งหมด (Enable All)",
					Style:    discordgo.SuccessButton,
					CustomID: "module_action_enable_all",
					Emoji:    &discordgo.ComponentEmoji{Name: "🟢"},
				},
				discordgo.Button{
					Label:    "ปิดทั้งหมด (Disable All)",
					Style:    discordgo.DangerButton,
					CustomID: "module_action_disable_all",
					Emoji:    &discordgo.ComponentEmoji{Name: "🔴"},
				},
				discordgo.Button{
					Label:    "รีเฟรช (Refresh)",
					Style:    discordgo.SecondaryButton,
					CustomID: "module_action_refresh",
					Emoji:    &discordgo.ComponentEmoji{Name: "🔄"},
				},
			},
		},
	}

	if len(selectOptions) == 0 {
		components = components[1:]
	}
	return embed, components, nil
}

// Sensitive options require a separate choice. Bulk enabling groups never
// opts a guild into collecting message content or member activity.
func moduleOptions() []guildmodule.Group {
	return append(guildmodule.Groups(),
		guildmodule.Group{Key: "member_logs", Name: "Member logs", Emoji: "📋", Description: "บันทึกสมาชิก ต้องเปิด Logs และ Server Members Intent"},
		guildmodule.Group{Key: "message_logs", Name: "Message logs", Emoji: "📋", Description: "บันทึกข้อความ ต้องเปิด Logs และ Message Content Intent"})
}
func moduleOption(key string) (guildmodule.Group, bool) {
	for _, g := range moduleOptions() {
		if g.Key == key {
			return g, true
		}
	}
	return guildmodule.Group{}, false
}
