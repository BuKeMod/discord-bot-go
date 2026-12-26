package guildsettings

import (
	"context"
	"strings"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

type ModuleFilter struct {
	Search, Category, Status string
}

// SelectModules returns all matches in catalog key order before UI pagination.
func SelectModules(ctx context.Context, store *storage.Store, registry *feature.Registry, guild string, filter ModuleFilter) ([]ToggleGroup, error) {
	groups, err := ToggleGroups(ctx, store, registry, guild)
	if err != nil {
		return nil, err
	}
	return selectGroups(groups, registry, filter), nil
}

func selectGroups(groups []ToggleGroup, registry *feature.Registry, filter ModuleFilter) []ToggleGroup {
	terms := strings.Fields(strings.ToLower(filter.Search))
	category, status := normalize(filter.Category), normalize(filter.Status)
	selected := groups[:0]
	for _, g := range groups {
		if category != "" && !g.inCategory(category) {
			continue
		}
		if status != "" && status != g.status() {
			continue
		}
		if len(terms) > 0 {
			g.Match = g.matchReason(registry, terms)
			if g.Match == "" {
				continue
			}
		}
		selected = append(selected, g)
	}
	return selected
}

func normalize(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func (g ToggleGroup) inCategory(category string) bool {
	if normalize(g.HelpHeading) == category || normalize(g.Name) == category || normalize(g.Key) == category {
		return true
	}
	for _, m := range g.Members {
		if normalize(m.Category) == category {
			return true
		}
	}
	return false
}

func (g ToggleGroup) status() string {
	if !g.Allowed {
		return "restricted"
	}
	if g.Enabled {
		return "enabled"
	}
	return "disabled"
}

func (g ToggleGroup) matchReason(reg *feature.Registry, terms []string) string {
	matches := func(value string) bool {
		value = strings.ToLower(value)
		for _, term := range terms {
			if strings.Contains(value, term) {
				return true
			}
		}
		return false
	}
	switch {
	case matches(g.Name):
		return "ชื่อกลุ่ม"
	case matches(g.Key):
		return "คีย์กลุ่ม " + g.Key
	case matches(g.Description):
		return "คำอธิบายกลุ่ม"
	case matches(g.HelpHeading):
		return "หมวด " + g.HelpHeading
	}
	for _, m := range g.Members {
		switch {
		case matches(m.Name):
			return "ชื่อฟีเจอร์ " + m.Name
		case matches(m.ID):
			return "ID " + m.ID + " · " + m.Name
		case matches(m.Description):
			return "คำอธิบาย · " + m.Name
		case matches(m.Category):
			return "หมวด " + m.Category + " · " + m.Name
		}
		for _, keyword := range m.Keywords {
			if matches(keyword) {
				return "คีย์เวิร์ด " + keyword + " · " + m.Name
			}
		}
		mod, _ := reg.LookupFeature(m.ID)
		for _, command := range mod.Commands {
			d := command.Definition
			if (d.Type == 0 || d.Type == discordgo.ChatApplicationCommand) && matches("/"+d.Name) {
				return "คำสั่ง /" + d.Name + " · " + m.Name
			}
		}
	}
	for _, o := range g.OptIns {
		if matches(o.Name) || matches(o.Key) || matches(o.Description) {
			return "ตัวเลือก " + o.Name
		}
	}
	return ""
}
