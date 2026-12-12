package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
)

type SyncOptions struct {
	Global, Preview, Prune, ClearGlobal, ClearGuild bool
}

type scopePlan struct {
	guild                             string
	added, edited, removed, unchanged []*discordgo.ApplicationCommand
	empty                             bool
	prune                             bool
}

// Compare the wire format so integer choice values round-trip through Discord's JSON.
// Ignore assigned IDs and implicit defaults. Keep option and choice order significant.
func normalized(cmd *discordgo.ApplicationCommand) (string, error) {
	c := *cmd
	c.ID, c.ApplicationID, c.GuildID, c.Version = "", "", "", ""
	if c.Type == 0 {
		c.Type = discordgo.ChatApplicationCommand
	}
	if c.DefaultPermission != nil && *c.DefaultPermission {
		c.DefaultPermission = nil
	}
	if c.DMPermission != nil && *c.DMPermission {
		c.DMPermission = nil
	}
	if c.NSFW != nil && !*c.NSFW {
		c.NSFW = nil
	}
	if c.Contexts != nil {
		v := slices.Sorted(slices.Values(*c.Contexts))
		c.Contexts = &v
		if slices.Equal(v, []discordgo.InteractionContextType{0, 1, 2}) {
			c.Contexts = nil
		}
	}
	if c.IntegrationTypes != nil {
		v := slices.Sorted(slices.Values(*c.IntegrationTypes))
		c.IntegrationTypes = &v
		if slices.Equal(v, []discordgo.ApplicationIntegrationType{0}) {
			c.IntegrationTypes = nil
		}
	}
	c.Options = normalizeOptions(c.Options)
	b, err := json.Marshal(c)
	return string(b), err
}

func normalizeOptions(options []*discordgo.ApplicationCommandOption) []*discordgo.ApplicationCommandOption {
	var result []*discordgo.ApplicationCommandOption
	for _, option := range options {
		if option == nil {
			continue
		}
		o := *option
		o.Options = normalizeOptions(o.Options)
		if len(o.Choices) == 0 {
			o.Choices = nil
		}
		o.ChannelTypes = slices.Sorted(slices.Values(o.ChannelTypes))
		result = append(result, &o)
	}
	return result
}

func planScope(s *discordgo.Session, app, guild string, want []*discordgo.ApplicationCommand, prune bool) (scopePlan, error) {
	p := scopePlan{guild: guild, prune: prune}
	existing, err := s.ApplicationCommands(app, guild)
	if err != nil {
		return p, fmt.Errorf("read Discord commands: %w", err)
	}
	p.empty = len(existing) == 0
	current := map[string]*discordgo.ApplicationCommand{}
	for _, c := range existing {
		if c == nil || c.Name == "" {
			return p, errors.New("invalid Discord command")
		}
		if c.Type == 0 || c.Type == discordgo.ChatApplicationCommand {
			current[c.Name] = c
		}
	}
	for _, c := range want {
		old := current[c.Name]
		delete(current, c.Name)
		if old == nil {
			p.added = append(p.added, c)
			continue
		}
		a, err := normalized(c)
		if err != nil {
			return p, err
		}
		b, err := normalized(old)
		if err != nil {
			return p, err
		}
		if a == b {
			p.unchanged = append(p.unchanged, c)
		} else {
			p.edited = append(p.edited, c)
		}
	}
	for _, c := range current {
		p.removed = append(p.removed, c)
	}
	sort.Slice(p.removed, func(i, j int) bool { return p.removed[i].Name < p.removed[j].Name })
	return p, nil
}

func names(cmds []*discordgo.ApplicationCommand) []string {
	out := make([]string, len(cmds))
	for i, c := range cmds {
		out[i] = c.Name
	}
	return out
}

func (p scopePlan) report() {
	scope := "global"
	if p.guild != "" {
		scope = "guild/" + p.guild
	}
	key := "remove"
	if !p.prune {
		key = "kept_until_prune"
	}
	slog.Info("command plan", "scope", scope, "add", names(p.added), "edit", names(p.edited), key, names(p.removed), "unchanged", names(p.unchanged))
}

func (p scopePlan) apply(s *discordgo.Session, app string) error {
	if p.empty && len(p.added) > 0 {
		_, err := s.ApplicationCommandBulkOverwrite(app, p.guild, p.added)
		return err
	}
	// POST upserts by name and type, leaving unrelated commands untouched.
	for _, cmd := range slices.Concat(p.added, p.edited) {
		if _, err := s.ApplicationCommandCreate(app, p.guild, cmd); err != nil {
			return fmt.Errorf("upsert /%s: %w", cmd.Name, err)
		}
	}
	if p.prune {
		for _, cmd := range p.removed {
			if cmd.ID == "" {
				return fmt.Errorf("missing command ID for /%s", cmd.Name)
			}
			if err := s.ApplicationCommandDelete(app, p.guild, cmd.ID); err != nil {
				return fmt.Errorf("delete /%s: %w", cmd.Name, err)
			}
		}
	}
	return nil
}

// Sync reads every requested scope before writing, and populates the target before cleanup.
func Sync(s *discordgo.Session, app, guild string, r *feature.Registry, o SyncOptions) error {
	var defs []*discordgo.ApplicationCommand
	if r != nil {
		defs = r.Definitions()
	}
	if len(defs) == 0 {
		return errors.New("refusing to sync an empty command catalog")
	}
	if (!o.Global || o.ClearGuild) && guild == "" {
		return errors.New("guild sync requires DISCORD_GUILD_ID")
	}
	if o.Global && o.ClearGlobal || !o.Global && o.ClearGuild {
		return errors.New("cannot clear the target scope")
	}
	target, other := guild, ""
	if o.Global {
		target, other = "", guild
	}
	p, err := planScope(s, app, target, defs, o.Prune)
	if err != nil {
		return err
	}
	plans := []scopePlan{p}
	if o.ClearGlobal || o.ClearGuild {
		cleanup, err := planScope(s, app, other, nil, true)
		if err != nil {
			return err
		}
		plans = append(plans, cleanup)
	}
	for _, p := range plans {
		p.report()
	}
	if o.Preview {
		return nil
	}
	for _, p := range plans {
		if err := p.apply(s, app); err != nil {
			return fmt.Errorf("sync failed (guild=%q), retry to resume: %w", p.guild, err)
		}
	}
	return nil
}
