package guildsettings

import (
	"context"
	"errors"
	"sort"
	"sync"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/guildmodule"
	"personal-discord-bot/internal/storage"
)

var ErrModuleNotAllowed = errors.New("module not allowed")
var ErrStaleModuleVersion = storage.ErrStaleModuleVersion

var moduleGuildLocks sync.Map

func moduleGuildLock(guild string) *sync.Mutex {
	lock, _ := moduleGuildLocks.LoadOrStore(guild, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

type Toggle struct {
	guildmodule.Group
	Enabled, Allowed bool
	Version          int64
	State            string
}

// EffectiveText reflects known blockers only. A configured switch is not a
// successful health check, and live Discord permissions may be unknown.
func (t Toggle) EffectiveText() string {
	switch t.State {
	case "Enabled":
		return "เปิดใช้งาน"
	case "Unknown", "":
		return "ไม่ทราบ"
	default:
		return "หยุดอยู่"
	}
}

type ToggleGroup struct {
	Toggle
	Readiness string
	Reports   map[string]feature.HealthReport
	Match     string
	Members   []feature.Descriptor
	OptIns    []Toggle
}

// Switches puts the primary switch first, followed by independent logging choices.
func (g ToggleGroup) Switches() []Toggle {
	return append([]Toggle{g.Toggle}, g.OptIns...)
}

var logOptions = []struct {
	guildmodule.Group
	featureID, channel string
	intent             discordgo.Intent
}{
	{guildmodule.Group{Key: "member_logs", Name: "ประวัติสมาชิก", Emoji: "📋", Description: "บันทึกสมาชิก ต้องเปิด Logs และ Server Members Intent"}, "Logs_member", "member", discordgo.IntentsGuildMembers},
	{guildmodule.Group{Key: "message_logs", Name: "ประวัติข้อความ", Emoji: "📋", Description: "บันทึกข้อความ ต้องเปิด Logs และ Message Content Intent"}, "Logs_message", "message", discordgo.IntentsMessageContent},
}

// ToggleGroups combines the catalog and this guild's switches for both admin views.
func ToggleGroups(ctx context.Context, store *storage.Store, registry *feature.Registry, guild string) ([]ToggleGroup, error) {
	lock := moduleGuildLock(guild)
	lock.Lock()
	defer lock.Unlock()
	groups := catalogGroups(registry)
	for i := range groups {
		group := &groups[i]
		enabled, version, err := store.GetGuildModuleVersion(ctx, guild, group.Key)
		if err != nil {
			return nil, err
		}
		group.Enabled, group.Version = enabled, version
		group.Allowed = store.GroupAllowed(guild, group.Key)
		group.State = "Unknown"
		switch {
		case !group.Allowed:
			group.State = "Restricted"
		case !group.Enabled:
			group.State = "Disabled"
		case group.Key == "welcome":
			welcome, err := store.Welcome(ctx, guild)
			if err == nil {
				if welcome.Channel == "" {
					group.State = "Needs Setup"
				} else if module, ok := registry.LookupFeature("welcome"); ok && module.Intents&discordgo.IntentsGuildMembers == 0 {
					group.State = "Missing Intent"
				}
			}
		}
		if group.Key == "logs" && group.Allowed {
			for _, option := range logOptions {
				enabled, version, err := store.GetGuildModuleVersion(ctx, guild, option.Key)
				if err != nil {
					return nil, err
				}
				child := Toggle{Group: option.Group, Enabled: enabled, Allowed: store.GroupAllowed(guild, option.Key), Version: version}
				module, found := registry.LookupFeature(option.featureID)
				switch {
				case !child.Allowed:
					child.State = "Restricted"
				case !child.Enabled:
					child.State = "Disabled"
				case !group.Enabled:
					child.State = "Suspended"
				case !found:
					child.State = "Unknown"
				case module.Intents&option.intent == 0:
					child.State = "Missing Intent"
				default:
					channel, err := store.LogChannel(ctx, guild, option.channel)
					switch {
					case err != nil:
						child.State = "Unknown"
					case channel == "":
						child.State = "Needs Setup"
					default:
						child.State = "Enabled"
					}
				}
				group.OptIns = append(group.OptIns, child)
			}
		}
	}
	return groups, nil
}

func catalogGroups(registry *feature.Registry) []ToggleGroup {
	members := map[string][]feature.Descriptor{}
	for _, m := range registry.Catalog() {
		if !m.AlwaysEnabled && m.Group != "" {
			members[m.Group] = append(members[m.Group], m.Descriptor)
		}
	}
	if registry == nil {
		for _, g := range guildmodule.Groups() {
			members[g.Key] = nil
		}
	}
	var groups []ToggleGroup
	for key, list := range members {
		sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
		g, builtIn := guildmodule.Lookup(key)
		// Legacy modules with only a generated ID/name use the existing localized
		// entry. Built-in defaults remain stable even for a solo feature.
		if len(list) == 1 {
			d := list[0]
			if !builtIn {
				g = guildmodule.Group{Key: key, DefaultEnabled: d.DefaultEnabled}
			}
			if !builtIn || d.Description != "" || d.Category != "" || d.Name != d.ID {
				g.Name, g.Description, g.HelpHeading = d.Name, d.Description, d.Category
			}
		}
		groups = append(groups, ToggleGroup{Toggle: Toggle{Group: g}, Members: list})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Key < groups[j].Key })
	return groups
}

// ModuleOptions lists the keys accepted by the individual change controls.
func ModuleOptions(registry *feature.Registry) []guildmodule.Group {
	var options []guildmodule.Group
	for _, group := range catalogGroups(registry) {
		options = append(options, group.Group)
		if group.Key == "logs" {
			for _, child := range logOptions {
				options = append(options, child.Group)
			}
		}
	}
	return options
}

// SetModule applies owner restrictions and notifies running features after a
// successful disable. Callers must authorize the user separately.
func SetModule(ctx context.Context, store *storage.Store, registry *feature.Registry, guild, key string, enabled bool) error {
	_, version, err := store.GetGuildModuleVersion(ctx, guild, key)
	if err != nil {
		return err
	}
	return SetModuleAtVersion(ctx, store, registry, guild, key, enabled, version)
}

// SetModuleAtVersion applies one authorized toggle from the version displayed to
// the administrator and notifies the registry only after a committed disable.
func SetModuleAtVersion(ctx context.Context, store *storage.Store, registry *feature.Registry, guild, key string, enabled bool, expectedVersion int64) error {
	lock := moduleGuildLock(guild)
	lock.Lock()
	defer lock.Unlock()
	if store == nil || !store.GroupAllowed(guild, key) {
		return ErrModuleNotAllowed
	}
	found := false
	for _, group := range ModuleOptions(registry) {
		if group.Key == key {
			found = true
			break
		}
	}
	if !found {
		return ErrModuleNotAllowed
	}
	changed, _, err := store.SetModuleEnabledAtVersion(ctx, guild, key, enabled, expectedVersion)
	if err != nil {
		if errors.Is(err, storage.ErrStaleModuleVersion) {
			return ErrStaleModuleVersion
		}
		return err
	}
	if !changed {
		return nil
	}
	group := key
	if key == "member_logs" || key == "message_logs" {
		group = "logs"
	}
	if registry != nil {
		registry.InvalidateHealth(guild, group)
	}
	if !enabled && registry != nil {
		registry.NotifyGroupDisabled(guild, key)
	}
	return nil
}
