package admin_module

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	u "personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/guildmodule"
	"personal-discord-bot/internal/guildsettings"
	"personal-discord-bot/internal/storage"
)

type handler struct {
	feature.Dependencies
	views panelViews
}
type panelFilter struct {
	Session  *discordgo.Session `json:"-"`
	Refresh  bool               `json:"-"`
	Registry *feature.Registry  `json:"-"`
	Search   string             `json:"q,omitempty"`
	Category string             `json:"c,omitempty"`
	Status   string             `json:"s,omitempty"`
	Page     int                `json:"p"`
	ViewID   string             `json:"-"`
}

func New(d feature.Dependencies) feature.Module {
	h := &handler{Dependencies: d}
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
					Options: []*discordgo.ApplicationCommandOption{
						{Type: discordgo.ApplicationCommandOptionString, Name: "search", Description: "ค้นหาระบบที่ตรงอย่างน้อยหนึ่งคำ"},
						{Type: discordgo.ApplicationCommandOptionString, Name: "category", Description: "กรองตามหมวด"},
						{Type: discordgo.ApplicationCommandOptionString, Name: "status", Description: "กรองตามสถานะ", Choices: []*discordgo.ApplicationCommandOptionChoice{
							{Name: "เปิดอยู่", Value: "enabled"}, {Name: "ปิดอยู่", Value: "disabled"}, {Name: "จำกัดโดยเจ้าของบอท (Restricted)", Value: "restricted"},
						}},
						{Type: discordgo.ApplicationCommandOptionInteger, Name: "page", Description: "หน้า"},
						{Type: discordgo.ApplicationCommandOptionBoolean, Name: "refresh", Description: "ตรวจความพร้อมใหม่สำหรับหน้านี้"},
					},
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

	filter := panelFilter{Session: s, Registry: feature.CurrentRegistry(ctx)}
	for _, o := range i.ApplicationCommandData().Options {
		switch o.Name {
		case "search":
			filter.Search, _ = o.Value.(string)
		case "category":
			filter.Category, _ = o.Value.(string)
		case "status":
			filter.Status, _ = o.Value.(string)
		case "refresh":
			filter.Refresh, _ = o.Value.(bool)
		case "page":
			if v, ok := o.Value.(float64); ok && v >= 1 {
				filter.Page = int(v) - 1
			}
		}
	}
	filter.ViewID = h.views.remember(i.GuildID, filter)
	embed, components, err := buildControlPanel(ctx, h.Store, i.GuildID, guildName, filter)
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
	if strings.HasPrefix(customID, "module_bulk_") && (i.Member.User == nil || i.Member.User.ID == "") {
		return true, respondModuleFailure(s, i)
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

	filter := panelFilter{Session: s, Registry: feature.CurrentRegistry(ctx)}
	if kind, data, ok := strings.Cut(customID, ":"); ok {
		switch kind {
		case "module_page", "module_load":
			filter.Refresh = kind == "module_load"
			if err := json.Unmarshal([]byte(data), &filter); err != nil {
				return true, respondModuleFailure(s, i)
			}
			filter.ViewID = h.views.remember(i.GuildID, filter)
		case "module_toggle_select", "module_return":
			view, found := h.views.get(i.GuildID, data)
			if !found {
				return true, respondStaleModuleVersion(s, i)
			}
			view.Session, view.Registry = s, filter.Registry
			filter = view
			customID = kind
		case "module_bulk_start":
			target := data == "on" || strings.HasPrefix(data, "on:")
			if data != "on" && data != "off" && !strings.HasPrefix(data, "on:") && !strings.HasPrefix(data, "off:") {
				return true, respondModuleFailure(s, i)
			}
			if idx := strings.IndexByte(data, ':'); idx >= 0 {
				view, found := h.views.get(i.GuildID, data[idx+1:])
				if !found {
					return true, respondStaleModuleVersion(s, i)
				}
				view.Session, view.Registry = s, filter.Registry
				filter = view
			}
			preview, err := guildsettings.PreviewBulk(ctx, h.Store, feature.CurrentRegistry(ctx), i.GuildID, guildsettings.ModuleFilter{Search: filter.Search, Category: filter.Category, Status: filter.Status}, target)
			if err != nil {
				return true, respondModuleFailure(s, i)
			}
			actor := ""
			if i.Member != nil && i.Member.User != nil {
				actor = i.Member.User.ID
			}
			token := h.views.rememberBulk(i.GuildID, actor, filter, preview, target)
			return true, h.renderBulkPreviewPage(s, i, token, bulkView{guild: i.GuildID, actor: actor, filter: guildsettings.ModuleFilter{Search: filter.Search, Category: filter.Category, Status: filter.Status}, preview: preview, target: target}, 0)
		case "module_bulk_page", "module_bulk_confirm", "module_bulk_cancel":
			token, pageValue := data, ""
			if kind == "module_bulk_page" {
				parts := strings.Split(data, ":")
				if len(parts) != 2 {
					return true, respondStaleModuleVersion(s, i)
				}
				pageValue, token = parts[0], parts[1]
			}
			actor := ""
			if i.Member != nil && i.Member.User != nil {
				actor = i.Member.User.ID
			}
			view, found := h.views.getBulk(i.GuildID, actor, token)
			if !found {
				return true, respondStaleModuleVersion(s, i)
			}
			if kind == "module_bulk_page" {
				page, err := strconv.Atoi(pageValue)
				if err != nil || page < 0 {
					return true, respondModuleFailure(s, i)
				}
				return true, h.renderBulkPreviewPage(s, i, token, view, page)
			}
			if kind == "module_bulk_cancel" {
				filter.Search, filter.Category, filter.Status = view.filter.Search, view.filter.Category, view.filter.Status
				filter.ViewID = h.views.remember(i.GuildID, filter)
				customID = "module_action_refresh"
			}
			if kind == "module_bulk_cancel" {
				break
			}
			if err := guildsettings.ApplyBulk(ctx, h.Store, feature.CurrentRegistry(ctx), i.GuildID, view.filter, view.preview, view.target); err != nil {
				if errors.Is(err, guildsettings.ErrBulkMembershipChanged) || errors.Is(err, guildsettings.ErrStaleModuleVersion) {
					return true, respondStaleModuleVersion(s, i)
				}
				return true, respondModuleFailure(s, i)
			}
			filter.Search, filter.Category, filter.Status = view.filter.Search, view.filter.Category, view.filter.Status
		}
	}
	if strings.HasPrefix(customID, "module_set:") {
		parts := strings.SplitN(customID, ":", 6)
		if len(parts) < 5 {
			return true, respondStaleModuleVersion(s, i)
		}
		if (parts[1] != "on" && parts[1] != "off") || parts[2] != componentTag(i.GuildID) {
			return true, respondModuleFailure(s, i)
		}
		if len(parts) == 6 {
			view, found := h.views.get(i.GuildID, parts[5])
			if !found {
				return true, respondStaleModuleVersion(s, i)
			}
			view.Session, view.Registry = s, filter.Registry
			filter = view
		}
		var key string
		for _, option := range moduleOptions(feature.CurrentRegistry(ctx)) {
			if componentTag(option.Key) == parts[3] {
				key = option.Key
				break
			}
		}
		if key == "" {
			return true, respondModuleFailure(s, i)
		}
		if _, ok := moduleOption(key, feature.CurrentRegistry(ctx)); !ok || !h.Store.GroupAllowed(i.GuildID, key) {
			return true, respondModuleFailure(s, i)
		}
		enabled := parts[1] == "on"
		version, err := strconv.ParseInt(parts[4], 36, 64)
		if err != nil || version < 0 {
			return true, respondModuleFailure(s, i)
		}
		if err := guildsettings.SetModuleAtVersion(ctx, h.Store, feature.CurrentRegistry(ctx), i.GuildID, key, enabled, version); err != nil {
			if errors.Is(err, guildsettings.ErrStaleModuleVersion) {
				return true, respondStaleModuleVersion(s, i)
			}
			return true, respondModuleFailure(s, i)
		}
	}
	switch customID {
	case "module_toggle_select":
		id, label, detail := "module_confirm_enable_all", "เปิดระบบทั้งหมด", "เปิดทุกระบบที่อนุญาต การเก็บข้อมูลที่ต้องขออนุญาตแยกจะไม่ถูกเปิดเพิ่ม"
		cancelID := "module_action_refresh"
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
			on, version, err := h.Store.GetGuildModuleVersion(ctx, i.GuildID, item.Key)
			if err != nil {
				return true, respondModuleFailure(s, i)
			}
			id, label, detail = moduleSetID(i.GuildID, item.Key, true, version), "เปิด "+item.Name, item.Description
			if on {
				id, label = moduleSetID(i.GuildID, item.Key, false, version), "ปิด "+item.Name
				detail += "\nเมื่อปิด ระบบนี้จะหยุดทำงานจนกว่าจะเปิดอีกครั้ง"
			}
			if filter.ViewID != "" {
				id += ":" + filter.ViewID
				cancelID = "module_return:" + filter.ViewID
			}
		}
		return true, u.Menu(s, i, label+"?", detail, u.Row(u.Button(id, "ยืนยัน"), u.Button(cancelID, "ยกเลิก")))
	case "module_action_refresh":
		filter.Refresh = true
	}

	guildName := "เซิร์ฟเวอร์นี้"
	if s != nil && s.State != nil {
		if g, err := s.State.Guild(i.GuildID); err == nil && g != nil {
			guildName = g.Name
		}
	}

	filter.ViewID = h.views.remember(i.GuildID, filter)
	embed, components, err := buildControlPanel(ctx, h.Store, i.GuildID, guildName, filter)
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

func respondStaleModuleVersion(s *discordgo.Session, i *discordgo.InteractionCreate) error {
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content:    "This module setting changed since you opened the confirmation. Refresh the panel and try again.",
			Flags:      discordgo.MessageFlagsEphemeral,
			Components: []discordgo.MessageComponent{u.Row(u.Button("module_action_refresh", "Refresh"))},
		},
	})
}

func buildControlPanel(ctx context.Context, store *storage.Store, guildID, guildName string, filter panelFilter) (*discordgo.MessageEmbed, []discordgo.MessageComponent, error) {
	options, err := guildsettings.SelectModules(ctx, store, filter.Registry, guildID, guildsettings.ModuleFilter{Search: filter.Search, Category: filter.Category, Status: filter.Status})
	if err != nil {
		return nil, nil, err
	}

	// Leave room for the introduction and keep each group's switches together.
	const textLimit = 3900
	type panelPage struct {
		groups  []guildsettings.ToggleGroup
		reserve int
		text    []rune
		options []discordgo.SelectMenuOption
	}
	panels := []panelPage{{}}
	for _, group := range options {
		var statusLines []string
		var selectOptions []discordgo.SelectMenuOption
		var names []string
		for _, m := range group.Members {
			names = append(names, m.Name)
		}
		for index, item := range group.Switches() {
			status := "ปิดอยู่"
			if item.Enabled {
				status = "เปิดอยู่"
			}
			if !item.Allowed {
				status = "🔒 จำกัดโดยเจ้าของบอท (Restricted) · ติดต่อเจ้าของบอท"
			} else {
				selectOptions = append(selectOptions, discordgo.SelectMenuOption{
					Label: shorten(fmt.Sprintf("%s %s [%s]", item.Emoji, item.Name, status), 100),
					Value: item.Key, Description: shorten(item.Description, 100),
				})
				status += " · การทำงาน: " + item.EffectiveText() + " · " + item.State
			}
			if item.State == "Disabled" {
				status += " · เปิดสวิตช์เพื่อใช้งาน"
			}
			if index > 0 {
				if item.State == "Suspended" {
					status += " (พักไว้จนกว่าจะเปิดกลุ่มหลัก)"
				}
				statusLines = append(statusLines, "  ↳ "+item.Name+" — "+status)
				continue
			}
			detail := item.Description
			if group.Match != "" {
				detail += "\n  ตรงกับ" + group.Match
			}
			if item.HelpHeading != "" {
				detail = item.HelpHeading + " · " + detail
			}
			if len(names) > 1 || (len(names) == 1 && names[0] != item.Name) {
				detail = strings.Join(names, ", ") + "\n  " + detail
			}
			line := fmt.Sprintf("• %s **%s**: %s\n  %s", item.Emoji, item.Name, status, detail)
			statusLines = append(statusLines, line)
		}
		reserve := 0
		if group.Enabled && group.Allowed {
			reserve = 48 + min(50, utf8.RuneCountInString(group.Name)) + 160*len(group.Members)
		}
		lines := []rune(strings.Join(statusLines, "\n") + "\n")
		current := &panels[len(panels)-1]
		if len(current.text) > 0 && (len(current.options)+len(selectOptions) > 25 || len(current.text)+len(lines)+current.reserve+reserve > textLimit) {
			panels = append(panels, panelPage{})
			current = &panels[len(panels)-1]
		}
		current.options = append(current.options, selectOptions...)
		current.groups = append(current.groups, group)
		current.reserve += reserve
		for len(lines) > textLimit {
			current.text = lines[:textLimit:textLimit]
			lines = lines[textLimit:]
			panels = append(panels, panelPage{})
			current = &panels[len(panels)-1]
		}
		current.text = append(current.text, lines...)
	}
	pages := len(panels)
	page := max(0, min(filter.Page, pages-1))
	selected := panels[page]
	selectOptions := selected.options
	guildsettings.AssessPage(ctx, filter.Registry, filter.Session, guildID, selected.groups, filter.Refresh)
	var details strings.Builder
	for _, group := range selected.groups {
		if !group.Allowed || !group.Enabled {
			continue
		}
		fmt.Fprintf(&details, "\n**%s** · %s\n", shorten(group.Name, 50), group.Readiness)
		for _, m := range group.Members {
			report := group.Reports[m.ID]
			fmt.Fprintf(&details, "↳ %s · %s — %s\n", shorten(m.Name, 35), report.State, shorten(report.Detail, 90))
		}
	}

	embed := &discordgo.MessageEmbed{
		Title: fmt.Sprintf("🎛️ จัดการระบบ — %s", guildName),
		Color: 0x5865F2,
		Description: "เลือกดูรายละเอียดก่อนยืนยัน การเปิดระบบอาจต้องตั้งค่าเพิ่ม กดตรวจความพร้อมเพื่อดูสิ่งที่ขาด\n\n" +
			string(selected.text) + shorten(details.String(), max(1, textLimit-len(selected.text))),
		Footer: &discordgo.MessageEmbedFooter{
			Text: "เฉพาะ Administrator เท่านั้นที่มีสิทธิ์เปลี่ยนการตั้งค่าระบบ",
		},
		Timestamp: time.Now().Format(time.RFC3339),
	}

	selectID := "module_toggle_select"
	if filter.ViewID != "" {
		selectID += ":" + filter.ViewID
	}
	components := []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.SelectMenu{
					CustomID:    selectID,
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
					CustomID: bulkStartID(filter, true),
					Emoji:    &discordgo.ComponentEmoji{Name: "🟢"},
				},
				discordgo.Button{
					Label:    "ปิดทั้งหมด",
					Style:    discordgo.DangerButton,
					CustomID: bulkStartID(filter, false),
					Emoji:    &discordgo.ComponentEmoji{Name: "🔴"},
				},
			},
		},
	}

	nav := components[1].(discordgo.ActionsRow)
	// Keep the search with the button, without storing per-user sessions.
	pageButton := func(target int, label string) discordgo.Button {
		filter.Page = target
		data, _ := json.Marshal(filter)
		return u.Button("module_page:"+string(data), label)
	}
	refresh := pageButton(page, "โหลดใหม่")
	refresh.CustomID = strings.Replace(refresh.CustomID, "module_page:", "module_load:", 1)
	var pagination discordgo.ActionsRow
	// Long queries still support direct navigation via the slash command.
	if utf8.RuneCountInString(pageButton(pages-1, "").CustomID) <= 100 {
		nav.Components = append(nav.Components, refresh)
		if page > 0 {
			pagination.Components = append(pagination.Components, pageButton(page-1, "ก่อนหน้า"))
		}
		if page+1 < pages {
			pagination.Components = append(pagination.Components, pageButton(page+1, "ถัดไป"))
		}
	} else if pages > 1 {
		embed.Footer.Text += " · ใช้ /module พร้อมตัวกรองเดิมและระบุ page หรือ refresh"
	}
	if len(pagination.Components) > 0 {
		components = append(components, pagination)
	}
	nav.Components = append(nav.Components, u.Button("setup_doctor", "ตรวจความพร้อม"), u.Button("setup_home", "หน้าหลัก"))
	components[1] = nav
	if len(selectOptions) == 0 {
		components = components[1:]
	}
	embed.Footer.Text += fmt.Sprintf(" · พบ %d กลุ่ม · หน้า %d/%d", len(options), page+1, pages)
	return embed, components, nil
}

func bulkStartID(filter panelFilter, target bool) string {
	value := "off"
	if target {
		value = "on"
	}
	if filter.ViewID != "" {
		return "module_bulk_start:" + value + ":" + filter.ViewID
	}
	return "module_bulk_start:" + value
}

func (h *handler) renderBulkPreviewPage(s *discordgo.Session, i *discordgo.InteractionCreate, token string, view bulkView, page int) error {
	const pageSize = 10
	pages := max(1, (len(view.preview.Changes)+pageSize-1)/pageSize)
	page = max(0, min(page, pages-1))
	var b strings.Builder
	fmt.Fprintf(&b, "คำค้น %q · หมวด %q · สถานะ %q\n", shorten(view.filter.Search, 100), shorten(view.filter.Category, 50), shorten(view.filter.Status, 30))
	fmt.Fprintf(&b, "ตรงเงื่อนไข %d · จะเปลี่ยน %d · อยู่ที่เป้าหมายแล้ว %d · ยกเว้น %d\n", view.preview.Matched, view.preview.Changing, view.preview.Already, view.preview.Excluded)
	if view.target {
		b.WriteString("การเก็บข้อมูลที่เคยอนุญาตจะกลับมาทำงานเมื่อผ่านเงื่อนไข ระบบจะคงค่าความยินยอมที่ตั้งไว้\n")
	} else {
		b.WriteString("งานที่กำลังทำในกลุ่มที่จะปิดจะหยุดหลังบันทึกสำเร็จ\n")
	}
	b.WriteString("กลุ่มที่จะเปลี่ยน\n")
	start, end := page*pageSize, min((page+1)*pageSize, len(view.preview.Changes))
	if start == end {
		b.WriteString("ไม่มีรายการ\n")
	}
	for _, group := range view.preview.Changes[start:end] {
		fmt.Fprintf(&b, "• %s [%s]\n", shorten(group.Name, 80), shorten(group.Key, 80))
	}
	fmt.Fprintf(&b, "หน้า %d/%d", page+1, pages)
	rows := []discordgo.MessageComponent{}
	var nav []discordgo.MessageComponent
	if page > 0 {
		nav = append(nav, u.Button(fmt.Sprintf("module_bulk_page:%d:%s", page-1, token), "ก่อนหน้า"))
	}
	if page+1 < pages {
		nav = append(nav, u.Button(fmt.Sprintf("module_bulk_page:%d:%s", page+1, token), "ถัดไป"))
	}
	if len(nav) > 0 {
		rows = append(rows, u.Row(nav...))
	}
	confirmLabel := "ยืนยันเปิด"
	if !view.target {
		confirmLabel = "ยืนยันปิด"
	}
	rows = append(rows, u.Row(u.Button("module_bulk_confirm:"+token, confirmLabel), u.Button("module_bulk_cancel:"+token, "ยกเลิก")))
	return u.Menu(s, i, "ตรวจผลกระทบก่อนเปลี่ยนหลายกลุ่ม", b.String(), rows...)
}

func shorten(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit-1]) + "…"
}

func componentTag(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:12])
}

func moduleSetID(guild, key string, enabled bool, version int64) string {
	action := "off"
	if enabled {
		action = "on"
	}
	return fmt.Sprintf("module_set:%s:%s:%s:%s", action, componentTag(guild), componentTag(key), strconv.FormatInt(version, 36))
}

// Sensitive options require a separate choice. Bulk enabling groups never
// opts a guild into collecting message content or member activity.
func moduleOptions(registries ...*feature.Registry) []guildmodule.Group {
	if len(registries) > 0 {
		return guildsettings.ModuleOptions(registries[0])
	}
	return guildsettings.ModuleOptions(nil)
}
func moduleOption(key string, registries ...*feature.Registry) (guildmodule.Group, bool) {
	for _, g := range moduleOptions(registries...) {
		if g.Key == key {
			return g, true
		}
	}
	return guildmodule.Group{}, false
}
