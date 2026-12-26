package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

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
	opts := []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "search", Description: "ค้นหาชื่อหรือคำอธิบายฟีเจอร์", MaxLength: 100},
		{Type: discordgo.ApplicationCommandOptionString, Name: "category", Description: "หมวดหมู่ฟีเจอร์", MaxLength: 50},
		{Type: discordgo.ApplicationCommandOptionInteger, Name: "page", Description: "เลขหน้า", MinValue: float64Ptr(1), MaxValue: 100},
	}
	return feature.Module{Name: "Admin_settings", Group: "moderation", AlwaysEnabled: true, ComponentPrefix: "settings:", ComponentHandler: h.component, AdminComponents: true, Commands: []feature.Command{
		{Definition: &discordgo.ApplicationCommand{Name: "settings", Description: "ค้นหาและตั้งค่าฟีเจอร์ของบอท", DefaultMemberPermissions: &admin, Options: opts}, Execute: h.settings},
		{Definition: &discordgo.ApplicationCommand{Name: "doctor", Description: "ตรวจความพร้อมและดูวิธีแก้ไข", DefaultMemberPermissions: &admin, Options: opts}, Execute: h.doctor},
	}}
}
func float64Ptr(v float64) *float64 { return &v }
func isAdmin(i *discordgo.InteractionCreate) bool {
	return i != nil && i.Member != nil && i.Member.Permissions&discordgo.PermissionAdministrator != 0
}
func command(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, name string, store *storage.Store) (string, error) {
	if !isAdmin(i) {
		return "เฉพาะ Administrator เท่านั้น", nil
	}
	r := feature.CurrentRegistry(ctx)
	if r == nil {
		return "", fmt.Errorf("registry unavailable")
	}
	if name == "doctor" {
		return "", doctor(ctx, s, i, r, store)
	}
	return "", render(ctx, i, r, option(i, "search"), option(i, "category"), int(featureutil.Integer(i, "page", 1))-1, store)
}
func (h *handler) settings(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	return command(ctx, s, i, "settings", h.Store)
}
func (h *handler) doctor(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	return command(ctx, s, i, "doctor", h.Store)
}

type doctorFilter struct {
	Query    string `json:"q,omitempty"`
	Category string `json:"c,omitempty"`
	Page     int    `json:"p,omitempty"`
}

func doctor(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, r *feature.Registry, store *storage.Store) error {
	filter := doctorFilter{option(i, "search"), option(i, "category"), int(featureutil.Integer(i, "page", 1)) - 1}
	renderDoctor(ctx, s, i, r, store, filter, false)
	return nil
}

func renderDoctor(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, r *feature.Registry, store *storage.Store, filter doctorFilter, refresh bool) {
	list := []feature.Module{}
	cat := filter.Category
	query := strings.ToLower(filter.Query)
	for _, m := range r.Catalog() {
		d := m.Descriptor
		matches := query == "" || strings.Contains(strings.ToLower(d.Name+" "+d.Description+" "+strings.Join(d.Keywords, " ")), query)
		if m.Health != nil && matches && (cat == "" || d.Category == cat) && (store == nil || m.Group == "" || store.GroupAllowed(i.GuildID, m.Group)) {
			list = append(list, m)
		}
	}
	page := min(max(filter.Page, 0), len(list))
	start := page * 20
	if start > len(list) {
		start = len(list)
	}
	end := start + 20
	if end > len(list) {
		end = len(list)
	}
	lines := []string{}
	actions := []discordgo.MessageComponent{}
	reports := guildsettings.HealthPage(ctx, store, r, s, i.GuildID, list[start:end], refresh)
	for _, m := range list[start:end] {
		name := m.Descriptor.Name
		report := reports[m.Descriptor.ID]
		lines = append(lines, fmt.Sprintf("**%s** · %s\n%s", name, report.State, report.Detail))
		if report.State != "Ready" && report.State != "Disabled" && m.Settings != nil && len(actions) < 5 {
			target := map[string]string{"ticket": "ticket:start", "welcome": "welcome:home", "logs": "logs:home"}[m.Descriptor.ID]
			if target != "" {
				actions = append(actions, featureutil.Button("settings:"+target, "ตั้งค่า"+name))
			}
		}
	}
	if len(lines) == 0 {
		lines = append(lines, "ไม่มีระบบที่ตรงกับคำค้นหา")
	}
	rows := []discordgo.MessageComponent{}
	if len(actions) > 0 {
		rows = append(rows, featureutil.Row(actions...))
	}
	data, _ := json.Marshal(filter)
	id := "settings:doctor:" + string(data)
	var nav []discordgo.MessageComponent
	if len([]rune(id)) <= 100 {
		nav = append(nav, featureutil.Button(id, "ตรวจหน้านี้อีกครั้ง"))
	}
	rows = append(rows, featureutil.Row(append(nav, featureutil.Button("setup_module", "เปิดหรือปิดระบบ"), featureutil.Button("setup_home", "หน้าหลัก"))...))
	feature.SetComponents(ctx, rows)
	feature.SetEmbed(ctx, &discordgo.MessageEmbed{Title: "ตรวจความพร้อม", Description: strings.Join(lines, "\n\n"), Color: 0x5865F2})
}
func (h *handler) component(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (bool, error) {
	id := i.MessageComponentData().CustomID
	if !strings.HasPrefix(id, "settings:") {
		return false, nil
	}
	if !isAdmin(i) {
		return true, reply(s, i, "เฉพาะ Administrator เท่านั้น")
	}
	if i.GuildID == "" {
		return true, reply(s, i, "คำสั่งนี้ใช้ได้ในเซิร์ฟเวอร์เท่านั้น")
	}
	r := feature.CurrentRegistry(ctx)
	if r == nil {
		return true, reply(s, i, "ไม่พบรายการฟีเจอร์")
	}
	if data, ok := strings.CutPrefix(id, "settings:doctor:"); ok {
		var filter doctorFilter
		if json.Unmarshal([]byte(data), &filter) != nil {
			return true, reply(s, i, "ตัวเลือกไม่ถูกต้อง")
		}
		ctx, out := feature.ContextWithResponse(ctx)
		renderDoctor(ctx, s, i, r, h.Store, filter, true)
		return true, featureutil.Menu(s, i, out.Embed.Title, out.Embed.Description, out.Components...)
	}
	parts := strings.Split(id, ":")
	if id == "settings:pick" {
		vals := i.MessageComponentData().Values
		if len(vals) != 1 {
			return true, reply(s, i, "กรุณาเลือกหนึ่งฟีเจอร์")
		}
		m, ok := r.LookupFeature(vals[0])
		if !ok || m.Settings == nil || !h.allowed(i.GuildID, m) {
			return true, reply(s, i, "ฟีเจอร์นี้ไม่มีการตั้งค่าหรือถูกจำกัด")
		}
		return true, m.Settings.Render(ctx, s, i)
	}
	if len(parts) == 3 {
		m, ok := r.LookupFeature(parts[1])
		if !ok || m.Settings == nil || !h.allowed(i.GuildID, m) {
			return true, reply(s, i, "ฟีเจอร์นี้ไม่มีการตั้งค่าหรือถูกจำกัด")
		}
		defer r.InvalidateHealth(i.GuildID, m.Group)
		return true, m.Settings.Handle(ctx, s, i)
	}
	return true, reply(s, i, "ตัวเลือกไม่ถูกต้อง")
}
func (h *handler) allowed(guild string, m feature.Module) bool {
	return h.Store == nil || m.Group == "" || h.Store.GroupAllowed(guild, m.Group)
}
func render(ctx context.Context, i *discordgo.InteractionCreate, r *feature.Registry, q, cat string, page int, store *storage.Store) error {
	mods := r.Catalog()
	sort.Slice(mods, func(a, b int) bool { return mods[a].Descriptor.Name < mods[b].Descriptor.Name })
	matches := []feature.Module{}
	for _, m := range mods {
		d := m.Descriptor
		if m.Settings == nil || (store != nil && m.Group != "" && !store.GroupAllowed(i.GuildID, m.Group)) {
			continue
		}
		if cat != "" && cat != d.Category {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(d.Name+" "+d.Description+" "+strings.Join(d.Keywords, " ")), strings.ToLower(q)) {
			continue
		}
		matches = append(matches, m)
	}
	const n = 20
	pages := (len(matches) + n - 1) / n
	if pages < 1 {
		pages = 1
	}
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}
	a := page * n
	b := a + n
	if b > len(matches) {
		b = len(matches)
	}
	lines := []string{}
	providers := []discordgo.SelectMenuOption{}
	for _, m := range matches[a:b] {
		d := m.Descriptor
		lines = append(lines, fmt.Sprintf("• **%s** · %s", d.Name, d.Description))
		if m.Settings != nil {
			label := d.Name
			if len([]rune(label)) > 100 {
				label = string([]rune(label)[:100])
			}
			desc := d.Description
			if len([]rune(desc)) > 100 {
				desc = string([]rune(desc)[:100])
			}
			providers = append(providers, discordgo.SelectMenuOption{Label: label, Value: d.ID, Description: desc})
		}
	}
	if len(lines) == 0 {
		lines = append(lines, "ไม่มีฟีเจอร์ที่ตรงกับคำค้นหา")
	}
	rows := []discordgo.MessageComponent{}
	if len(providers) > 0 {
		rows = append(rows, discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.SelectMenu{CustomID: "settings:pick", Placeholder: "เลือกฟีเจอร์เพื่อตั้งค่า", Options: providers, MaxValues: 1}}})
	}
	rows = append(rows, featureutil.Row(featureutil.Button("setup_home", "หน้าหลัก"), featureutil.Button("setup_doctor", "ตรวจความพร้อม")))
	emb := &discordgo.MessageEmbed{Title: "ตั้งค่าเพิ่มเติม", Description: strings.Join(lines, "\n"), Footer: &discordgo.MessageEmbedFooter{Text: fmt.Sprintf("หน้า %d/%d · ใช้ /settings พร้อม search, category หรือ page", page+1, pages)}}
	feature.SetEmbed(ctx, emb)
	feature.SetComponents(ctx, rows)
	return nil
}
func option(i *discordgo.InteractionCreate, name string) string {
	for _, o := range i.ApplicationCommandData().Options {
		if o.Name == name {
			return o.StringValue()
		}
	}
	return ""
}
func reply(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) error {
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: msg, Flags: discordgo.MessageFlagsEphemeral}})
}
