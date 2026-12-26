package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"personal-discord-bot/features"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/guildmodule"
	"personal-discord-bot/internal/storage"
)

// runPolicyCommand is an offline, explicit migration path from retired restriction settings.
func runPolicyCommand(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] != "set" && args[0] != "list") {
		return errors.New("usage: discord-bot policy set -db PATH -actor OWNER_ID -guild GUILD_ID -group GROUP_KEY -restricted true|false | policy list -db PATH [-guild GUILD_ID]")
	}
	operation := args[0]
	flags := flag.NewFlagSet("policy "+operation, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dbPath := flags.String("db", "", "SQLite database path (policy list requires an existing baseline)")
	actor := flags.String("actor", "", "Bot Owner Discord ID recorded in audit history")
	guild := flags.String("guild", "", "Guild ID")
	group := flags.String("group", "", "stable toggle group key")
	restricted := flags.String("restricted", "", "true or false")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 || strings.TrimSpace(*dbPath) == "" {
		return errors.New("-db must name the SQLite database path")
	}
	if info, statErr := os.Stat(*dbPath); statErr == nil && !info.Mode().IsRegular() {
		return errors.New("-db must be a regular SQLite database file")
	} else if statErr != nil && !os.IsNotExist(statErr) {
		return fmt.Errorf("inspect SQLite database: %w", statErr)
	} else if statErr != nil && operation == "list" {
		return errors.New("policy list requires an existing baseline SQLite database; it will not create one")
	}
	if operation == "list" && *guild != "" && !config.Snowflake(*guild) {
		return errors.New("-guild must be a valid Discord ID")
	}
	if operation == "set" && (!config.Snowflake(*actor) || !config.Snowflake(*guild) || !knownRestrictionGroup(*group) || (*restricted != "true" && *restricted != "false")) {
		return errors.New("set requires a valid -actor and -guild ID, installed -group key, and -restricted true|false")
	}
	store, err := storage.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("database is not a supported baseline: %w", err)
	}
	defer store.Close()
	if operation == "set" {
		before, err := store.GuildModuleRestrictions(ctx)
		if err != nil {
			return err
		}
		wasRestricted := before[*guild][*group]
		if err := store.SetGuildModuleRestriction(ctx, *actor, *guild, *group, *restricted == "true"); err != nil {
			return err
		}
		current, err := store.GuildModuleRestrictions(ctx)
		if err != nil {
			return err
		}
		active := current[*guild][*group]
		if active != (*restricted == "true") {
			return errors.New("restriction could not be verified; inspect database before serving")
		}
		entry, err := store.GuildModuleRestrictionAuditFor(ctx, *guild, *group)
		if err != nil {
			return err
		}
		if entry == nil && active {
			return errors.New("active restriction has no audit evidence; inspect database before serving")
		}
		if entry != nil && entry.IsRestricted != active {
			return errors.New("latest audit evidence does not match current restriction; inspect database before serving")
		}
		if entry != nil {
			fmt.Fprintf(out, "Verified current restriction=%t; latest audit actor=%s time=%s guild=%s group=%s previous=%t new=%t (operator-supplied actor for this command: %s)", active, entry.Actor, entry.ChangedAt, entry.Guild, entry.Group, entry.WasRestricted, entry.IsRestricted, *actor)
			if wasRestricted == active {
				fmt.Fprintln(out, "; no change was needed")
			} else {
				fmt.Fprintln(out)
			}
		} else {
			fmt.Fprintf(out, "Verified current restriction=%t; operator-supplied actor=%s guild=%s group=%s; no change was needed\n", active, *actor, *guild, *group)
		}
		return nil
	}
	active, err := store.GuildModuleRestrictions(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Active SQLite restrictions:")
	for guildID, groups := range active {
		if *guild != "" && guildID != *guild {
			continue
		}
		for groupKey := range groups {
			fmt.Fprintf(out, "guild=%s group=%s restricted=true\n", guildID, groupKey)
		}
	}
	fmt.Fprintln(out, "Restriction audit history:")
	entries, err := store.GuildModuleRestrictionAudit(ctx, *guild, 100)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		fmt.Fprintf(out, "actor=%s time=%s guild=%s group=%s previous=%t new=%t\n", entry.Actor, entry.ChangedAt, entry.Guild, entry.Group, entry.WasRestricted, entry.IsRestricted)
	}
	if len(entries) == 0 {
		fmt.Fprintln(out, "No restriction changes recorded.")
	}
	return nil
}

func knownRestrictionGroup(key string) bool {
	if _, ok := guildmodule.Lookup(key); ok {
		return true
	}
	switch key {
	case "member_logs", "message_logs", storage.TicketArchiveChannelRestriction, storage.TicketArchiveDMRestriction, storage.TicketArchiveNoArchiveRestriction:
		return true
	}
	registry, err := features.New(feature.Dependencies{})
	if err != nil {
		return false
	}
	for _, module := range registry.Catalog() {
		if module.Group == key && !module.AlwaysEnabled {
			return true
		}
	}
	return false
}
