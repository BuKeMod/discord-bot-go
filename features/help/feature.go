package help

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/guildmodule"
)

func New(d feature.Dependencies) feature.Module {
	return feature.Module{
		Name: "help",
		Commands: []feature.Command{
			{
				Definition: &discordgo.ApplicationCommand{
					Name:        "help",
					Description: "แสดงรายการคำสั่งทั้งหมดและวิธีใช้งาน",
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
					examples := map[string]string{}
					for _, def := range defs {
						if !feature.CanUse(def, i.Member) {
							continue
						}
						if mod := registry.CommandGroup(def.Name); mod != "" && enabled != nil && !enabled[mod] {
							continue
						}
						key := feature.CommandGroup(ctx, def.Name)
						group, ok := guildmodule.Lookup(key)
						if !ok {
							group, _ = guildmodule.Lookup("utility")
						}
						if examples[group.HelpHeading] == "" {
							examples[group.HelpHeading] = usage(def)
						}
						line := fmt.Sprintf("`/%s` — %s", def.Name, def.Description)
						categories[group.HelpHeading] = append(categories[group.HelpHeading], line)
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
						embed.Description += "\nผู้ดูแลใช้ `/setup` เพื่อตรวจห้องและสิทธิ์ที่ขาด ใช้ `/module` เพื่อเปิดกลุ่มที่ปิดอยู่"
					}
					for _, group := range guildmodule.Groups() {
						cat := group.HelpHeading
						lines := categories[cat]
						if len(lines) == 0 {
							continue
						}
						delete(categories, cat)
						value := "ตัวอย่าง  `" + examples[cat] + "`"
						for _, line := range lines {
							if len([]rune(value))+1+len([]rune(line)) > 1024 {
								embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{Name: cat, Value: value})
								value = line
							} else {
								value += "\n" + line
							}
						}
						embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{Name: cat, Value: value})
					}
					feature.SetEmbed(ctx, embed)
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
