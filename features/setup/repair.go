package setup

import (
	"context"
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
)

// repairTarget is a stored reference which no longer exists in its guild.
type repairTarget struct {
	key, oldID, label string
	role              bool
	channelType       discordgo.ChannelType
}

func (h *handler) executeRepair(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	if !isAdministrator(i) {
		return "⛔ เฉพาะผู้ดูแลระบบ (Administrator) เท่านั้นที่ตรวจหรือแก้การตั้งค่าได้", nil
	}
	if i.GuildID == "" {
		return "คำสั่งนี้ใช้ได้ภายในเซิร์ฟเวอร์เท่านั้น", nil
	}
	if h.Store == nil {
		return "⚠️ ฐานข้อมูลไม่พร้อมใช้งานในขณะนี้", nil
	}
	targets, err := h.missingRepairTargets(ctx, s, i.GuildID)
	if err != nil {
		return "ตรวจสอบการตั้งค่าไม่สำเร็จ กรุณาลอง `/repair` อีกครั้ง", nil
	}
	if len(targets) == 0 {
		return "✅ ไม่พบห้องหรือยศที่ตั้งค่าไว้แต่ถูกลบ", nil
	}
	options := make([]discordgo.SelectMenuOption, 0, len(targets))
	lines := make([]string, 0, len(targets))
	for _, target := range targets {
		if !h.Store.RepairAllowed(i.GuildID, target.key) {
			continue
		}
		value := encodeRepairTarget(target)
		if len(value) > 100 {
			continue
		}
		options = append(options, discordgo.SelectMenuOption{Label: target.label, Value: value, Description: "เดิม: " + target.oldID})
		lines = append(lines, fmt.Sprintf("• %s · `%s`", target.label, target.oldID))
	}
	if len(options) == 0 {
		return "ไม่พบรายการที่เจ้าของบอทอนุญาตให้แก้ในเซิร์ฟเวอร์นี้", nil
	}
	if len(options) > 25 {
		options = options[:25]
	}
	feature.SetEmbed(ctx, &discordgo.MessageEmbed{
		Title:       "🛠️ ซ่อมการตั้งค่าที่อ้างถึงรายการซึ่งถูกลบ",
		Description: strings.Join(lines, "\n") + "\n\nเลือกหนึ่งรายการเพื่อกำหนดตัวแทน แล้วกดยืนยันก่อนบันทึก",
		Color:       0xFEE75C,
	})
	feature.SetComponents(ctx, []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
		discordgo.SelectMenu{CustomID: "setup_repair_target", Placeholder: "เลือกรายการที่ต้องการซ่อม", Options: options, MinValues: intPtr(1), MaxValues: 1},
	}}})
	return "", nil
}

func (h *handler) missingRepairTargets(ctx context.Context, s *discordgo.Session, guild string) ([]repairTarget, error) {
	channels, err := s.GuildChannels(guild, discordgo.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	roles, err := s.GuildRoles(guild, discordgo.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	channelByID := make(map[string]*discordgo.Channel, len(channels))
	for _, channel := range channels {
		if channel != nil {
			channelByID[channel.ID] = channel
		}
	}
	roleIDs := make(map[string]bool, len(roles))
	for _, role := range roles {
		if role != nil {
			roleIDs[role.ID] = true
		}
	}
	var targets []repairTarget
	add := func(key, id string) {
		if id == "" {
			return
		}
		target, ok := repairReference(key, id)
		if !ok {
			return
		}
		if target.role {
			if !roleIDs[id] {
				targets = append(targets, target)
			}
		} else if !target.accepts(channelByID[id], guild, id) {
			targets = append(targets, target)
		}
	}
	welcome, err := h.Store.Welcome(ctx, guild)
	if err != nil {
		return nil, err
	}
	add("welcome_channel", welcome.Channel)
	logs, err := h.Store.AllLogChannels(ctx, guild)
	if err != nil {
		return nil, err
	}
	for _, kind := range []string{"voice", "message", "member", "mod", "all"} {
		add("log:"+kind, logs[kind])
	}
	cfg, err := h.Store.GetTicketConfig(ctx, guild)
	if err != nil {
		return nil, err
	}
	add("ticket_category", cfg.CategoryID)
	add("ticket_panel_channel", cfg.PanelChannelID)
	add("ticket_transcript_channel", cfg.TranscriptChannelID)
	add("ticket_log_channel", cfg.LogChannelID)
	add("ticket_support_role", cfg.SupportRoleID)
	return targets, nil
}

func encodeRepairTarget(target repairTarget) string {
	kind := "c"
	if target.role {
		kind = "r"
	}
	return kind + ":" + repairKeyToken(target.key) + ":" + target.oldID
}

func repairKeyToken(key string) string {
	if strings.HasPrefix(key, "log:") {
		return "log_" + strings.TrimPrefix(key, "log:")
	}
	return key
}

func decodeRepairTarget(value string) (repairTarget, bool) {
	parts := strings.SplitN(value, ":", 3)
	if len(parts) != 3 || parts[2] == "" {
		return repairTarget{}, false
	}
	key := parts[1]
	if strings.HasPrefix(key, "log_") {
		key = "log:" + strings.TrimPrefix(key, "log_")
	}
	target, ok := repairReference(key, parts[2])
	return target, ok && (parts[0] == "r" && target.role || parts[0] == "c" && !target.role)
}

func repairReference(key, id string) (repairTarget, bool) {
	t := repairTarget{key: key, oldID: id}
	switch key {
	case "welcome_channel":
		t.label = "ห้องต้อนรับ"
	case "log:ticket", "log:voice", "log:mod", "log:member", "log:message", "log:all":
		t.label = "ห้องบันทึก" + map[string]string{"mod": "การดูแลสมาชิก", "member": "สมาชิก", "voice": "เสียง", "message": "ข้อความ", "all": "ทั้งหมด", "ticket": "คำขอ"}[strings.TrimPrefix(key, "log:")]
	case "ticket_category":
		t.label = "หมวดห้องคำขอ"
		t.channelType = discordgo.ChannelTypeGuildCategory
	case "ticket_panel_channel":
		t.label = "ห้องรับเรื่อง"
	case "ticket_transcript_channel":
		t.label = "ห้องเก็บบทสนทนา"
	case "ticket_log_channel":
		t.label = "ห้องบันทึกการรับเรื่อง"
	case "ticket_support_role":
		t.label = "ยศทีมช่วยเหลือ"
		t.role = true
	default:
		return repairTarget{}, false
	}
	return t, true
}

func (t repairTarget) accepts(ch *discordgo.Channel, guild, id string) bool {
	return ch != nil && ch.ID == id && ch.GuildID == guild && (ch.Type == t.channelType || t.channelType == discordgo.ChannelTypeGuildText && isTextChannel(ch.Type))
}
func (t repairTarget) channelTypes() []discordgo.ChannelType {
	if t.channelType == discordgo.ChannelTypeGuildText {
		return []discordgo.ChannelType{discordgo.ChannelTypeGuildText, discordgo.ChannelTypeGuildNews}
	}
	return []discordgo.ChannelType{t.channelType}
}

func (h *handler) handleRepairComponent(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, id string) error {
	if id == "setup_repair_target" {
		values := i.MessageComponentData().Values
		if len(values) != 1 {
			return respond(s, i, "กรุณาเลือกรายการเดียว")
		}
		target, ok := decodeRepairTarget(values[0])
		if !ok || !h.Store.RepairAllowed(i.GuildID, target.key) {
			return respond(s, i, "รายการนี้ไม่ถูกต้องหรือถูกจำกัดโดยเจ้าของบอท")
		}
		row := discordgo.ActionsRow{}
		if target.role {
			row.Components = []discordgo.MessageComponent{discordgo.SelectMenu{MenuType: discordgo.RoleSelectMenu, CustomID: "setup_repair_role:" + repairKeyToken(target.key) + ":" + target.oldID, Placeholder: "เลือกยศ Support ใหม่", MinValues: intPtr(1), MaxValues: 1}}
		} else {
			row.Components = []discordgo.MessageComponent{discordgo.SelectMenu{MenuType: discordgo.ChannelSelectMenu, CustomID: "setup_repair_channel:" + repairKeyToken(target.key) + ":" + target.oldID, Placeholder: "เลือกห้องหรือหมวดหมู่ใหม่", MinValues: intPtr(1), MaxValues: 1, ChannelTypes: target.channelTypes()}}
		}
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: fmt.Sprintf("แทนที่ %s (`%s`) ด้วยรายการที่เลือกหรือไม่? กดยืนยันเพื่อบันทึก", target.label, target.oldID), Components: []discordgo.MessageComponent{row}, Flags: discordgo.MessageFlagsEphemeral}})
	}
	if strings.HasPrefix(id, "setup_repair_channel:") || strings.HasPrefix(id, "setup_repair_role:") {
		isRole := strings.HasPrefix(id, "setup_repair_role:")
		prefix := "setup_repair_channel:"
		if isRole {
			prefix = "setup_repair_role:"
		}
		parts := strings.SplitN(strings.TrimPrefix(id, prefix), ":", 2)
		if len(parts) != 2 {
			return respond(s, i, "ข้อมูลรายการไม่ถูกต้อง กรุณาเริ่ม `/repair` ใหม่")
		}
		kind := "c"
		if isRole {
			kind = "r"
		}
		target, ok := decodeRepairTarget(kind + ":" + parts[0] + ":" + parts[1])
		values := i.MessageComponentData().Values
		if !ok || len(values) != 1 || !h.Store.RepairAllowed(i.GuildID, target.key) {
			return respond(s, i, "รายการนี้ไม่ถูกต้องหรือถูกจำกัดโดยเจ้าของบอท")
		}
		newID := values[0]
		if isRole {
			roles, fetchErr := s.GuildRoles(i.GuildID, discordgo.WithContext(ctx))
			if fetchErr != nil || !selectableRepairRole(roles, i.GuildID, newID) {
				return respond(s, i, "ยศใหม่ใช้ไม่ได้ กรุณาเลือกยศปกติในเซิร์ฟเวอร์นี้")
			}
		} else {
			channel, err := s.Channel(newID, discordgo.WithContext(ctx))
			if err != nil || !target.accepts(channel, i.GuildID, newID) {
				return respond(s, i, "ตรวจสอบห้องใหม่ไม่ได้ กรุณาเลือกห้องที่ตรงประเภทในเซิร์ฟเวอร์นี้")
			}
		}
		confirmID := fmt.Sprintf("setup_repair_confirm:%s:%s:%s", repairKeyToken(target.key), target.oldID, newID)
		if len(confirmID) > 100 {
			return respond(s, i, "ข้อมูลรายการยาวเกินกว่าจะยืนยันได้ กรุณาเริ่มใหม่")
		}
		newMention := "<#" + newID + ">"
		if target.role {
			newMention = "<@&" + newID + ">"
		}
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: fmt.Sprintf("ยืนยันแทนที่ `%s` ด้วย %s?", target.oldID, newMention), Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.Button{Label: "ยืนยันและบันทึก", Style: discordgo.SuccessButton, CustomID: confirmID}, discordgo.Button{Label: "ยกเลิก", Style: discordgo.SecondaryButton, CustomID: "setup_repair_cancel"}}}}, Flags: discordgo.MessageFlagsEphemeral}})
	}
	if id == "setup_repair_cancel" {
		return finishRepair(s, i, "ยกเลิกแล้ว ไม่มีการเปลี่ยนแปลง")
	}
	if strings.HasPrefix(id, "setup_repair_confirm:") {
		parts := strings.SplitN(strings.TrimPrefix(id, "setup_repair_confirm:"), ":", 3)
		if len(parts) != 3 {
			return respond(s, i, "ข้อมูลยืนยันไม่ถูกต้อง กรุณาเริ่ม `/repair` ใหม่")
		}
		key := parts[0]
		if strings.HasPrefix(key, "log_") {
			key = "log:" + strings.TrimPrefix(key, "log_")
		}
		target, ok := repairReference(key, parts[1])
		if !ok || !h.Store.RepairAllowed(i.GuildID, target.key) {
			return respond(s, i, "รายการนี้ไม่ถูกต้องหรือถูกจำกัดโดยเจ้าของบอท")
		}
		missing, err := h.isStillMissing(ctx, s, i.GuildID, target)
		if err != nil || !missing {
			return respond(s, i, "การตั้งค่าเดิมไม่ขาดแล้ว หรือไม่สามารถตรวจสอบได้ กรุณาเริ่ม `/repair` ใหม่")
		}
		if target.role {
			roles, err := s.GuildRoles(i.GuildID, discordgo.WithContext(ctx))
			if err != nil || !selectableRepairRole(roles, i.GuildID, parts[2]) {
				return respond(s, i, "ยศใหม่ใช้ไม่ได้แล้ว กรุณาเริ่ม `/repair` ใหม่")
			}
		} else {
			channel, err := s.Channel(parts[2], discordgo.WithContext(ctx))
			if err != nil || !target.accepts(channel, i.GuildID, parts[2]) {
				return respond(s, i, "ห้องใหม่ใช้ไม่ได้แล้ว กรุณาเริ่ม `/repair` ใหม่")
			}
		}
		if err := h.Store.RepairSetting(ctx, i.GuildID, target.key, target.oldID, parts[2]); err != nil {
			return respond(s, i, "บันทึกไม่สำเร็จ การตั้งค่าเดิมอาจถูกแก้ไปแล้ว กรุณาเริ่ม `/repair` ใหม่")
		}
		feature.CurrentRegistry(ctx).InvalidateHealth(i.GuildID, "")
		return finishRepair(s, i, "✅ ซ่อมการตั้งค่าแล้ว")
	}
	return respond(s, i, "ไม่รู้จักคำสั่งซ่อมนี้ กรุณาเริ่ม `/repair` ใหม่")
}

func hasRole(roles []*discordgo.Role, id string) bool {
	for _, role := range roles {
		if role != nil && role.ID == id {
			return true
		}
	}
	return false
}

func selectableRepairRole(roles []*discordgo.Role, guildID, id string) bool {
	if id == guildID { // @everyone cannot be a ticket support role.
		return false
	}
	for _, role := range roles {
		if role != nil && role.ID == id {
			return !role.Managed
		}
	}
	return false
}

func (h *handler) isStillMissing(ctx context.Context, s *discordgo.Session, guild string, target repairTarget) (bool, error) {
	switch target.key {
	case "welcome_channel":
		w, err := h.Store.Welcome(ctx, guild)
		if err != nil || w.Channel != target.oldID {
			return false, err
		}
		return h.channelReferenceMissing(ctx, s, guild, target)
	case "log:ticket", "log:voice", "log:message", "log:member", "log:mod", "log:all":
		logs, err := h.Store.AllLogChannels(ctx, guild)
		if err != nil || logs[strings.TrimPrefix(target.key, "log:")] != target.oldID {
			return false, err
		}
		return h.channelReferenceMissing(ctx, s, guild, target)
	case "ticket_category", "ticket_support_role", "ticket_panel_channel", "ticket_transcript_channel", "ticket_log_channel":
		cfg, err := h.Store.GetTicketConfig(ctx, guild)
		if err != nil {
			return false, err
		}
		current := cfg.CategoryID
		if target.role {
			current = cfg.SupportRoleID
		} else {
			switch target.key {
			case "ticket_panel_channel":
				current = cfg.PanelChannelID
			case "ticket_transcript_channel":
				current = cfg.TranscriptChannelID
			case "ticket_log_channel":
				current = cfg.LogChannelID
			}
		}
		if current != target.oldID {
			return false, nil
		}
		if target.role {
			roles, err := s.GuildRoles(guild, discordgo.WithContext(ctx))
			if err != nil {
				return false, err
			}
			return !hasRole(roles, target.oldID), nil
		}
		return h.channelReferenceMissing(ctx, s, guild, target)
	}
	return false, fmt.Errorf("unsupported repair key %q", target.key)
}

func (h *handler) channelReferenceMissing(ctx context.Context, s *discordgo.Session, guild string, target repairTarget) (bool, error) {
	channels, err := s.GuildChannels(guild, discordgo.WithContext(ctx))
	if err != nil {
		return false, err
	}
	for _, c := range channels {
		if target.accepts(c, guild, target.oldID) {
			return false, nil
		}
	}
	return true, nil
}
func finishRepair(s *discordgo.Session, i *discordgo.InteractionCreate, message string) error {
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{Content: message, Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.Button{Label: "หน้าหลัก", Style: discordgo.SecondaryButton, CustomID: "setup_home"}}}}},
	})
}
