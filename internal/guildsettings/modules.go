package guildsettings

import (
	"context"
	"errors"

	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/guildmodule"
	"personal-discord-bot/internal/storage"
)

var ErrModuleNotAllowed = errors.New("module not allowed")

// ModuleOptions lists the existing toggle groups, including separately opted-in logs.
func ModuleOptions(registry *feature.Registry) []guildmodule.Group {
	groups := guildmodule.Groups()
	groups = append(groups,
		guildmodule.Group{Key: "member_logs", Name: "ประวัติสมาชิก", Emoji: "📋", Description: "บันทึกสมาชิก ต้องเปิด Logs และ Server Members Intent"},
		guildmodule.Group{Key: "message_logs", Name: "ประวัติข้อความ", Emoji: "📋", Description: "บันทึกข้อความ ต้องเปิด Logs และ Message Content Intent"})
	if registry != nil {
		for _, m := range registry.Catalog() {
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

// SetModule applies owner restrictions and notifies running features after a
// successful disable. Callers must authorize the user separately.
func SetModule(ctx context.Context, store *storage.Store, registry *feature.Registry, guild, key string, enabled bool) error {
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
	if err := store.SetModuleEnabled(ctx, guild, key, enabled); err != nil {
		return err
	}
	if !enabled {
		registry.NotifyGroupDisabled(guild, key)
	}
	return nil
}
