package admin_module

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	u "personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/guildmodule"
	"personal-discord-bot/internal/storage"
)

type handler struct {
	feature.Dependencies
}
type panelFilter struct {
	Registry         *feature.Registry
	Search, Category string
	Page             int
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
					Description:              "จัดการเปิด/ปิดระบบของบอทในเซิร์ฟเวอร์นี้ (สำหรับผู้ดูแลระบบ)",
					DefaultMemberPermissions: &adminPerm,
					Options:                  []*discordgo.ApplicationCommandOption{{Type: discordgo.ApplicationCommandOptionString, Name: "search", Description: "ค้นหาระบบ", Required: false}, {Type: discordgo.ApplicationCommandOptionString, Name: "category", Description: "กรองตามหมวด", Required: false}, {Type: discordgo.ApplicationCommandOptionInteger, Name: "page", Description: "หน้า", Required: false}},
				},
				Execute: h.executeModule,
			},
		},
		ComponentHandler: h.handleComponent,
		ComponentPrefix:  "module_",
		AdminComponents:  true,
	}
}

func (h *handler) executeModule(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	if h.Store == nil {
		return "ระบบฐานข้อมูลไม่พร้อมใช้งาน ไม่สามารถเปิด/ปิดระบบได้", nil
	}

	guildName := "เซิร์ฟเวอร์นี้"
	if s != nil && s.State != nil {
		if g, err := s.State.Guild(i.GuildID); err == nil && g != nil {
			guildName = g.Name
		}
	}

	search := ""
	category := ""
	page := 0
	for _, o := range i.ApplicationCommandData().Options {
		switch o.Name {
		case "search":
			if v, ok := o.Value.(string); ok {
				search = v
			}
		case "category":
			if v, ok := o.Value.(string); ok {
				category = v
			}
		case "page":
			if v, ok := o.Value.(float64); ok && v >= 1 {
				page = int(v) - 1
			}
		}
	}
	embed, components, err := buildControlPanel(ctx, h.Store, i.GuildID, guildName, panelFilter{Registry: feature.CurrentRegistry(ctx), Search: search, Category: category, Page: page})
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
	if i.GuildID == "" || i.Member == nil || i.Member.Permissions&discordgo.PermissionAdministrator == 0 {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "⛔ เฉพาะผู้ดูแลระบบ (Administrator) เท่านั้นที่มีสิทธิ์เปลี่ยนการตั้งค่าระบบ",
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

	search, category := "", ""
	page := 0
	if strings.HasPrefix(customID, "module_set:") {
		parts := strings.SplitN(customID, ":", 3)
		if len(parts) != 3 || (parts[1] != "on" && parts[1] != "off") {
			return true, respondModuleFailure(s, i)
		}
		key := parts[2]
		if _, ok := moduleOption(key, feature.CurrentRegistry(ctx)); !ok || !h.Store.GroupAllowed(i.GuildID, key) {
			return true, respondModuleFailure(s, i)
		}
		enabled := parts[1] == "on"
		if err := h.Store.SetModuleEnabled(ctx, i.GuildID, key, enabled); err != nil {
			return true, respondModuleFailure(s, i)
		}
		if !enabled {
			feature.NotifyGroupDisabled(ctx, i.GuildID, key)
		}
	}
	switch customID {
	case "module_toggle_select", "module_action_enable_all", "module_action_disable_all":
		id, label, detail := "module_confirm_enable_all", "เปิดระบบทั้งหมด", "เปิดทุกระบบที่อนุญาต การเก็บข้อมูลที่ต้องขออนุญาตแยกจะไม่ถูกเปิดเพิ่ม"
		if customID == "module_action_disable_all" {
			id, label, detail = "module_confirm_disable_all", "ปิดระบบทั้งหมด", "คำสั่งและงานเบื้องหลังของระบบที่ปิดได้จะหยุดทำงาน รวมถึงการรับเรื่องที่ยังเปิดอยู่"
		}
		if customID == "module_toggle_select" {
			vals := i.MessageComponentData().Values
			if len(vals) != 1 {
				return true, respondModuleFailure(s, i)
			}
			item, ok := moduleOption(vals[0], feature.CurrentRegistry(ctx))
			if !ok || !h.Store.GroupAllowed(i.GuildID, item.Key) {
				return true, respondModuleFailure(s, i)
			}
			on, err := h.Store.ModuleEnabled(ctx, i.GuildID, item.Key)
			if err != nil {
				return true, respondModuleFailure(s, i)
			}
			id, label, detail = "module_set:on:"+item.Key, "เปิด "+item.Name, item.Description
			if on {
				id, label = "module_set:off:"+item.Key, "ปิด "+item.Name
				detail += "\nเมื่อปิด ระบบนี้จะหยุดทำงานจนกว่าจะเปิดอีกครั้ง"
			}
		}
		return true, u.Menu(s, i, label+"?", detail, u.Row(u.Button(id, "ยืนยัน"), u.Button("module_action_refresh", "ยกเลิก")))
	case "module_confirm_enable_all":
		if err := h.Store.SetGuildModulesEnabled(ctx, i.GuildID, true); err != nil {
			slog.Warn("module setting operation failed", "operation", "enable_all", "guild", i.GuildID)
			return true, respondModuleFailure(s, i)
		}
	case "module_confirm_disable_all":
		if err := h.Store.SetGuildModulesEnabled(ctx, i.GuildID, false); err != nil {
			slog.Warn("module setting operation failed", "operation", "disable_all", "guild", i.GuildID)
			return true, respondModuleFailure(s, i)
		}
		feature.NotifyGroupDisabled(ctx, i.GuildID, "")
	case "module_action_refresh":
		// Just re-fetch and re-render
	}

	guildName := "เซิร์ฟเวอร์นี้"
	if s != nil && s.State != nil {
		if g, err := s.State.Guild(i.GuildID); err == nil && g != nil {
			guildName = g.Name
		}
	}

	embed, components, err := buildControlPanel(ctx, h.Store, i.GuildID, guildName, panelFilter{Registry: feature.CurrentRegistry(ctx), Search: search, Category: category, Page: page})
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

func buildControlPanel(ctx context.Context, store *storage.Store, guildID, guildName string, filter panelFilter) (*discordgo.MessageEmbed, []discordgo.MessageComponent, error) {
	modules, err := store.GetGuildModules(ctx, guildID)
	if err != nil {
		return nil, nil, err
	}

	var statusLines []string
	var selectOptions []discordgo.SelectMenuOption

	search, page, category := filter.Search, filter.Page, filter.Category
	options := moduleOptions(filter.Registry)
	if search != "" {
		filtered := options[:0]
		for _, o := range options {
			if strings.Contains(strings.ToLower(o.Name+" "+o.Description+" "+o.Key), strings.ToLower(search)) {
				filtered = append(filtered, o)
			}
		}
		options = filtered
	}
	if category != "" {
		categories := map[string]string{}
		if filter.Registry != nil {
			for _, m := range filter.Registry.Catalog() {
				if m.Group != "" && m.Descriptor.Category != "" {
					categories[m.Group] = m.Descriptor.Category
				}
			}
		}
		filtered := options[:0]
		for _, o := range options {
			if strings.EqualFold(o.Key, category) || strings.EqualFold(o.Name, category) || strings.EqualFold(o.HelpHeading, category) || strings.EqualFold(categories[o.Key], category) {
				filtered = append(filtered, o)
			}
		}
		options = filtered
	}
	pages := max(1, (len(options)+24)/25)
	page = max(0, min(page, pages-1))
	start := page * 25
	end := min(start+25, len(options))
	for _, item := range options[start:end] {
		if !store.GroupAllowed(guildID, item.Key) {
			statusLines = append(statusLines, "• 🔒 **"+item.Name+"** จำกัดโดยเจ้าของบอท")
			continue
		}
		enabled := modules[item.Key]
		statusEmoji := "ปิดอยู่"
		if enabled {
			statusEmoji = "เปิดอยู่"
		}
		statusLines = append(statusLines, fmt.Sprintf("• %s **%s**: %s", item.Emoji, item.Name, statusEmoji))

	}
	for _, item := range options[start:end] {
		if !store.GroupAllowed(guildID, item.Key) {
			continue
		}
		actionLabel := "[ปิดอยู่]"
		if modules[item.Key] {
			actionLabel = "[เปิดอยู่]"
		}
		selectOptions = append(selectOptions, discordgo.SelectMenuOption{
			Label:       fmt.Sprintf("%s %s %s", item.Emoji, item.Name, actionLabel),
			Value:       item.Key,
			Description: item.Description,
		})
	}

	embed := &discordgo.MessageEmbed{
		Title: fmt.Sprintf("🎛️ จัดการระบบ — %s", guildName),
		Color: 0x5865F2,
		Description: "เลือกดูรายละเอียดก่อนยืนยัน การเปิดระบบอาจต้องตั้งค่าเพิ่ม กดตรวจความพร้อมเพื่อดูสิ่งที่ขาด\n\n" +
			strings.Join(statusLines, "\n"),
		Footer: &discordgo.MessageEmbedFooter{
			Text: "เฉพาะ Administrator เท่านั้นที่มีสิทธิ์เปลี่ยนการตั้งค่าระบบ",
		},
		Timestamp: time.Now().Format(time.RFC3339),
	}

	components := []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.SelectMenu{
					CustomID:    "module_toggle_select",
					Placeholder: "เลือกระบบเพื่อดูรายละเอียด",
					MinValues:   &[]int{1}[0],
					MaxValues:   1,
					Options:     selectOptions,
				},
			},
		},
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    "เปิดทั้งหมด",
					Style:    discordgo.SuccessButton,
					CustomID: "module_action_enable_all",
					Emoji:    &discordgo.ComponentEmoji{Name: "🟢"},
				},
				discordgo.Button{
					Label:    "ปิดทั้งหมด",
					Style:    discordgo.DangerButton,
					CustomID: "module_action_disable_all",
					Emoji:    &discordgo.ComponentEmoji{Name: "🔴"},
				},
				discordgo.Button{
					Label:    "โหลดใหม่",
					Style:    discordgo.SecondaryButton,
					CustomID: "module_action_refresh",
					Emoji:    &discordgo.ComponentEmoji{Name: "🔄"},
				},
			},
		},
	}

	nav := components[1].(discordgo.ActionsRow)
	nav.Components = append(nav.Components, u.Button("setup_doctor", "ตรวจความพร้อม"), u.Button("setup_home", "หน้าหลัก"))
	components[1] = nav
	if len(selectOptions) == 0 {
		components = components[1:]
	}
	embed.Footer.Text += fmt.Sprintf(" · หน้า %d/%d", page+1, pages)
	return embed, components, nil
}

// Sensitive options require a separate choice. Bulk enabling groups never
// opts a guild into collecting message content or member activity.
func moduleOptions(registries ...*feature.Registry) []guildmodule.Group {
	groups := guildmodule.Groups()
	groups = append(groups,
		guildmodule.Group{Key: "member_logs", Name: "ประวัติสมาชิก", Emoji: "📋", Description: "บันทึกสมาชิก ต้องเปิด Logs และ Server Members Intent"},
		guildmodule.Group{Key: "message_logs", Name: "ประวัติข้อความ", Emoji: "📋", Description: "บันทึกข้อความ ต้องเปิด Logs และ Message Content Intent"})
	if len(registries) > 0 && registries[0] != nil {
		for _, m := range registries[0].Catalog() {
			if m.Group == "" || m.AlwaysEnabled {
				continue
			}
			if _, ok := guildmodule.Lookup(m.Group); ok {
				continue
			}
			groups = append(groups, guildmodule.Group{Key: m.Group, Name: m.Descriptor.Name, Description: m.Descriptor.Description, HelpHeading: m.Descriptor.Category, DefaultEnabled: m.Descriptor.DefaultEnabled})
		}
	}
	return groups
}
func moduleOption(key string, registries ...*feature.Registry) (guildmodule.Group, bool) {
	for _, g := range moduleOptions(registries...) {
		if g.Key == key {
			return g, true
		}
	}
	return guildmodule.Group{}, false
}
