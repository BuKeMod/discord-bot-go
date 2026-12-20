package help

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/guildmodule"
)

func New(d feature.Dependencies) feature.Module {
	return feature.Module{
		Name:            "help",
		ComponentPrefix: "help:",
		ComponentHandler: func(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (bool, error) {
			p, err := strconv.Atoi(strings.TrimPrefix(i.MessageComponentData().CustomID, "help:"))
			if err != nil || p < 1 {
				return true, nil
			}
			return true, featureutil.Navigate(ctx, s, i, "help", p)
		},
		Commands: []feature.Command{
			{
				Definition: &discordgo.ApplicationCommand{
					Name:        "help",
					Description: "แสดงรายการคำสั่งทั้งหมดและวิธีใช้งาน",
					Options:     []*discordgo.ApplicationCommandOption{{Type: discordgo.ApplicationCommandOptionInteger, Name: "page", Description: "เลขหน้าหมวดคำสั่ง", MinValue: float64Ptr(1), MaxValue: 100}},
				},
				Execute: func(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
					targetGuild := i.GuildID
					if targetGuild == "" {
						targetGuild = d.Config.GuildID
					}
					registry := feature.CurrentRegistry(ctx)
					if registry == nil {
						return "", fmt.Errorf("help requires command registry")
					}
					defs := registry.Definitions()
					var enabled map[string]bool
					if d.Store != nil {
						var err error
						enabled, err = d.Store.GetGuildModules(ctx, targetGuild)
						if err != nil {
							return "", err
						}
					}
					categories := make(map[string][]string)
					headings := map[string]string{}
					for _, g := range guildmodule.Groups() {
						headings[g.Key] = g.HelpHeading
					}
					for _, m := range registry.Catalog() {
						if m.Group != "" && headings[m.Group] == "" {
							headings[m.Group] = m.Descriptor.Category + " / " + m.Descriptor.Name
						}
					}
					examples := map[string]string{}
					for _, def := range defs {
						if !feature.CanUse(def, i.Member) {
							continue
						}
						if mod := registry.CommandGroup(def.Name); mod != "" && enabled != nil && !enabled[mod] {
							continue
						}
						key := feature.CommandGroup(ctx, def.Name)
						if headings[key] == "" {
							key = "utility"
						}
						if examples[key] == "" {
							examples[key] = usage(def)
						}
						line := fmt.Sprintf("`/%s` — %s", def.Name, def.Description)
						categories[key] = append(categories[key], line)
					}

					embed := &discordgo.MessageEmbed{
						Title:       "📖 คำสั่งที่ใช้ได้ในเซิร์ฟเวอร์นี้",
						Description: "เลือกคำสั่งจากหมวดที่เปิดอยู่แล้วกรอกค่าตามตัวอย่าง",
						Color:       0x5865F2,
						Timestamp:   time.Now().Format(time.RFC3339),
						Footer: &discordgo.MessageEmbedFooter{
							Text: "พิมพ์ / ตามด้วยชื่อคำสั่งเพื่อดูตัวเลือกเพิ่มเติม",
						},
					}

					if i.Member != nil && i.Member.Permissions&discordgo.PermissionAdministrator != 0 {
						embed.Description += "\nผู้ดูแลเริ่มที่ `/setup` · `/doctor` ตรวจความพร้อม · `/module` เปิดหรือปิดระบบ"
					}
					for _, group := range guildmodule.Groups() {
						cat := group.Key
						lines := categories[cat]
						if len(lines) == 0 {
							continue
						}
						delete(categories, cat)
						value := "ตัวอย่าง  `" + examples[cat] + "`"
						for _, line := range lines {
							if len([]rune(value))+1+len([]rune(line)) > 1024 {
								embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{Name: group.HelpHeading, Value: value})
								value = line
							} else {
								value += "\n" + line
							}
						}
						embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{Name: group.HelpHeading, Value: value})
					}
					for _, module := range registry.Catalog() {
						if module.Group == "" || module.AlwaysEnabled {
							continue
						}
						if _, builtIn := guildmodule.Lookup(module.Group); builtIn {
							continue
						}
						lines := categories[module.Group]
						if len(lines) == 0 {
							continue
						}
						delete(categories, module.Group)
						value := "ตัวอย่าง  `" + examples[module.Group] + "`"
						for _, line := range lines {
							if len([]rune(value))+1+len([]rune(line)) > 1024 {
								embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{Name: headings[module.Group], Value: value})
								value = line
							} else {
								value += "\n" + line
							}
						}
						embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{Name: headings[module.Group], Value: value})
					}
					page := int(featureutil.Integer(i, "page", 1)) - 1
					if page < 0 {
						page = 0
					}
					const perPage = 4
					totalPages := (len(embed.Fields) + perPage - 1) / perPage
					if totalPages < 1 {
						totalPages = 1
					}
					page = min(page, totalPages-1)
					start := page * perPage
					if start > len(embed.Fields) {
						start = len(embed.Fields)
					}
					end := start + perPage
					if end > len(embed.Fields) {
						end = len(embed.Fields)
					}
					embed.Fields = embed.Fields[start:end]
					embed.Footer.Text = fmt.Sprintf("หน้า %d/%d · พิมพ์ / ตามด้วยชื่อคำสั่งเพื่อดูตัวเลือก", page+1, totalPages)
					feature.SetEmbed(ctx, embed)
					if totalPages > 1 {
						prev := featureutil.Button(fmt.Sprintf("help:%d", page), "ก่อนหน้า")
						prev.Disabled = page == 0
						next := featureutil.Button(fmt.Sprintf("help:%d", page+2), "ถัดไป")
						next.Disabled = page+1 == totalPages
						feature.SetComponents(ctx, []discordgo.MessageComponent{featureutil.Row(prev, next)})
					}
					return "", nil
				},
			},
		},
	}
}

// Derive examples from a visible definition so disabled commands never appear as hints.
func usage(def *discordgo.ApplicationCommand) string {
	parts := []string{"/" + def.Name}
	options := def.Options
	for len(options) > 0 && (options[0].Type == discordgo.ApplicationCommandOptionSubCommand || options[0].Type == discordgo.ApplicationCommandOptionSubCommandGroup) {
		parts = append(parts, options[0].Name)
		options = options[0].Options
	}
	for _, o := range options {
		if !o.Required {
			continue
		}
		value := "<" + o.Description + ">"
		switch {
		case len(o.Choices) > 0:
			value = o.Choices[0].Name
		case o.Type == discordgo.ApplicationCommandOptionUser:
			value = "@สมาชิก"
		case o.Type == discordgo.ApplicationCommandOptionChannel:
			value = "#ทั่วไป"
		case o.Type == discordgo.ApplicationCommandOptionRole:
			value = "@ยศ"
		case o.Type == discordgo.ApplicationCommandOptionBoolean:
			value = "true"
		}
		parts = append(parts, o.Name+":"+value)
	}
	return strings.ReplaceAll(strings.Join(parts, " "), "`", "")
}
func float64Ptr(v float64) *float64 { return &v }
