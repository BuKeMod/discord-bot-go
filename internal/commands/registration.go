package commands

import (
	"fmt"
	"log/slog"

	"github.com/bwmarrin/discordgo"
)

// ClearGlobal deletes all global application commands across all servers.
func ClearGlobal(s *discordgo.Session, appID string) error {
	if _, err := s.ApplicationCommandBulkOverwrite(appID, "", []*discordgo.ApplicationCommand{}); err != nil {
		return fmt.Errorf("clear global commands: %w", err)
	}
	slog.Info("all global commands cleared successfully")
	return nil
}

// ClearAll deletes all global and guild-specific application commands.
func ClearAll(s *discordgo.Session, appID, guildID string) error {
	if err := ClearGlobal(s, appID); err != nil {
		return err
	}
	if guildID != "" {
		if _, err := s.ApplicationCommandBulkOverwrite(appID, guildID, []*discordgo.ApplicationCommand{}); err != nil {
			return fmt.Errorf("clear guild commands: %w", err)
		}
		slog.Info("guild commands cleared successfully", "guild", guildID)
	}
	return nil
}

// ListCommands fetches and prints all active global and guild commands from Discord.
func ListCommands(s *discordgo.Session, appID, guildID string) error {
	globalCmds, err := s.ApplicationCommands(appID, "")
	if err != nil {
		return fmt.Errorf("fetch global commands: %w", err)
	}
	fmt.Printf("\n=== Global Commands on Discord (%d) ===\n", len(globalCmds))
	if len(globalCmds) == 0 {
		fmt.Println("  (none)")
	}
	for _, cmd := range globalCmds {
		fmt.Printf("• /%-16s (ID: %s) - %s\n", cmd.Name, cmd.ID, cmd.Description)
	}

	if guildID != "" {
		guildCmds, err := s.ApplicationCommands(appID, guildID)
		if err != nil {
			return fmt.Errorf("fetch guild commands: %w", err)
		}
		fmt.Printf("\n=== Guild Commands on Discord (%d, Guild: %s) ===\n", len(guildCmds), guildID)
		if len(guildCmds) == 0 {
			fmt.Println("  (none)")
		}
		for _, cmd := range guildCmds {
			fmt.Printf("• /%-16s (ID: %s) - %s\n", cmd.Name, cmd.ID, cmd.Description)
		}
	}
	fmt.Println()
	return nil
}
