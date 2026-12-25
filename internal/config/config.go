package config

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
	"personal-discord-bot/internal/guildmodule"
)

type Config struct {
	BotOwnerID                               string
	Token, GuildID, DBPath                   string
	DashboardClientID, DashboardClientSecret string
	WelcomeEnabled                           bool
	RolesEnabled                             bool
	MemberLogsEnabled                        bool
	MessageLogsEnabled                       bool
	TicketTranscriptsEnabled                 bool
	GlobalCommands                           bool
	MultiGuild                               bool
	BotStatus                                string
	Warnings                                 []string
	AllowedGuilds                            []string
	DeniedModules                            map[string][]string
}

// HasMessageContent reports whether the running bot has the privileged intent needed to read ticket transcripts.
func (c Config) HasMessageContent() bool { return c.TicketTranscriptsEnabled || c.MessageLogsEnabled }

var ErrCredentials = errors.New("ต้องระบุ DISCORD_TOKEN และหากจำกัดเซิร์ฟเวอร์เดียวให้ตรวจ DISCORD_GUILD_ID ลองเปิดใน terminal ด้วย -setup หรือกำหนดค่าใน .env")

func Load() (Config, error) {
	return load()
}

// LoadWithGroups validates owner restrictions against the runtime feature catalog.
func LoadWithGroups(groups []string) (Config, error) { return load(groups...) }
func load(groups ...string) (Config, error) {
	values, err := readOptional(".env")
	if err != nil {
		return Config{}, err
	}
	lookup := func(name string) string {
		if v, ok := os.LookupEnv(name); ok {
			return v
		}
		return values[name]
	}
	if lookup("DISCORD_TOKEN") == "" {
		fallback, err := readOptional("/etc/discord-bot.env")
		if err != nil {
			return Config{}, err
		}
		for k, v := range fallback {
			if _, ok := values[k]; !ok {
				values[k] = v
			}
		}
	}
	if err := validateFileConfigKeys(values); err != nil {
		return Config{}, err
	}
	_, fromFile := values["DISCORD_GUILD_ID"]
	_, fromEnv := os.LookupEnv("DISCORD_GUILD_ID")
	c, err := parseScope(lookup, fromFile || fromEnv, groups...)
	c.Warnings = fileWarnings(values)
	return c, err
}

func readOptional(path string) (map[string]string, error) {
	values, err := godotenv.Read(path)
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("อ่าน %s ไม่ได้ ตรวจสิทธิ์และรูปแบบ KEY=value", path)
	}
	return values, nil
}

// LoadFile validates the supplied file independently of the process environment.
func LoadFile(path string) (Config, error) {
	return loadFile(path)
}
func LoadFileWithGroups(path string, groups []string) (Config, error) {
	return loadFile(path, groups...)
}
func loadFile(path string, groups ...string) (Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("read configuration file %s: %w", path, err)
	}
	defer file.Close()
	values, err := godotenv.Parse(file)
	if err != nil {
		return Config{}, fmt.Errorf("invalid .env syntax in %s", path)
	}
	if err := validateFileConfigKeys(values); err != nil {
		return Config{}, err
	}
	c, err := parseFileValues(values, groups...)
	c.Warnings = fileWarnings(values)
	return c, err
}

// Warn about possible misspellings while allowing additional deployment settings.
func fileWarnings(values map[string]string) []string {
	var warnings []string
	for key := range values {
		switch key {
		case "DISCORD_TOKEN", "DISCORD_GUILD_ID", "DB_PATH", "WELCOME_ENABLED",
			"MEMBER_LOGS_ENABLED", "MESSAGE_LOGS_ENABLED", "TICKET_TRANSCRIPTS_ENABLED",
			"ROLES_ENABLED", "GLOBAL_COMMANDS", "MULTI_GUILD", "BOT_STATUS",
			"BOT_ALLOWED_GUILDS", "BOT_DENIED_MODULES":
			continue
		}
		for _, prefix := range []string{"DISCORD_", "TICKET_", "MEMBER_LOGS_", "MESSAGE_LOGS_", "WELCOME_", "ROLES_"} {
			if strings.HasPrefix(key, prefix) {
				warnings = append(warnings, key)
				break
			}
		}
	}
	sort.Strings(warnings)
	return warnings
}

func validateFileConfigKeys(values map[string]string) error {
	for key := range values {
		for _, prefix := range []string{"DISCORD_GUILD_", "BOT_ALLOWED_", "BOT_DENIED_"} {
			if strings.HasPrefix(key, prefix) {
				switch key {
				case "DISCORD_GUILD_ID", "BOT_ALLOWED_GUILDS", "BOT_DENIED_MODULES":
					// Recognized keys in these namespaces.
				default:
					return fmt.Errorf("unknown configuration key %s", key)
				}
			}
		}
	}
	return nil
}

func parseFileValues(values map[string]string, groups ...string) (Config, error) {
	_, explicit := values["DISCORD_GUILD_ID"]
	return parseScope(func(name string) string { return values[name] }, explicit, groups...)
}
func parseScope(getenv func(string) string, guildConfigured bool, groups ...string) (Config, error) {
	c := Config{Token: strings.TrimSpace(getenv("DISCORD_TOKEN")), GuildID: strings.TrimSpace(getenv("DISCORD_GUILD_ID")), DBPath: getenv("DB_PATH")}
	var err error
	if value := getenv("MULTI_GUILD"); value != "" {
		c.MultiGuild, err = strconv.ParseBool(value)
		if err != nil {
			return c, fmt.Errorf("MULTI_GUILD must be true or false")
		}
	} else {
		// A configured legacy guild keeps the old single-guild behavior.
		// New token-only installs default to multi-guild.
		c.MultiGuild = !guildConfigured
		if guildConfigured && !Snowflake(c.GuildID) {
			return c, ErrCredentials
		}
	}
	if c.Token == "" {
		return c, ErrCredentials
	}
	if value := strings.TrimSpace(getenv("BOT_ALLOWED_GUILDS")); value != "" {
		for _, id := range strings.Split(value, ",") {
			id = strings.TrimSpace(id)
			if !Snowflake(id) {
				return c, fmt.Errorf("BOT_ALLOWED_GUILDS contains invalid guild ID")
			}
			c.AllowedGuilds = append(c.AllowedGuilds, id)
		}
	}
	c.DeniedModules = make(map[string][]string)
	if value := strings.TrimSpace(getenv("BOT_DENIED_MODULES")); value != "" {
		for _, entry := range strings.Split(value, ",") {
			parts := strings.Split(strings.TrimSpace(entry), ":")
			if len(parts) != 2 || !Snowflake(parts[0]) || !validDeniedModule(parts[1], groups...) {
				return c, fmt.Errorf("BOT_DENIED_MODULES entries must be GUILD_ID:module with valid IDs and modules")
			}
			c.DeniedModules[parts[0]] = append(c.DeniedModules[parts[0]], parts[1])
		}
	}
	if !c.MultiGuild && !Snowflake(c.GuildID) {
		return c, ErrCredentials
	}
	if !c.MultiGuild && len(c.AllowedGuilds) > 0 {
		allowedLegacyGuild := false
		for _, guild := range c.AllowedGuilds {
			if guild == c.GuildID {
				allowedLegacyGuild = true
				break
			}
		}
		if !allowedLegacyGuild {
			return c, fmt.Errorf("BOT_ALLOWED_GUILDS must include DISCORD_GUILD_ID in single-guild mode")
		}
	}
	if c.DBPath == "" {
		c.DBPath = "data/bot.db"
	}
	if value := getenv("WELCOME_ENABLED"); value != "" {
		c.WelcomeEnabled, err = strconv.ParseBool(value)
	}
	if err != nil {
		return c, fmt.Errorf("WELCOME_ENABLED must be true or false")
	}
	if value := getenv("ROLES_ENABLED"); value != "" {
		c.RolesEnabled, err = strconv.ParseBool(value)
		if err != nil {
			return c, fmt.Errorf("ROLES_ENABLED must be true or false")
		}
	}
	for _, toggle := range []struct {
		name    string
		enabled *bool
	}{
		{"TICKET_TRANSCRIPTS_ENABLED", &c.TicketTranscriptsEnabled},
		{"MEMBER_LOGS_ENABLED", &c.MemberLogsEnabled},
		{"MESSAGE_LOGS_ENABLED", &c.MessageLogsEnabled},
	} {
		if value := getenv(toggle.name); value != "" {
			*toggle.enabled, err = strconv.ParseBool(value)
			if err != nil {
				return c, fmt.Errorf("%s must be true or false", toggle.name)
			}
		}
	}
	if value := getenv("GLOBAL_COMMANDS"); value != "" {
		c.GlobalCommands, err = strconv.ParseBool(value)
		if err != nil {
			return c, fmt.Errorf("GLOBAL_COMMANDS must be true or false")
		}
	} else if c.MultiGuild {
		c.GlobalCommands = true
	}
	if c.MultiGuild && !c.GlobalCommands {
		return c, fmt.Errorf("MULTI_GUILD=true requires GLOBAL_COMMANDS=true")
	}
	if owner := strings.TrimSpace(getenv("BOT_OWNER_ID")); Snowflake(owner) {
		c.BotOwnerID = owner
	}
	c.DashboardClientID = strings.TrimSpace(getenv("DASHBOARD_CLIENT_ID"))
	c.DashboardClientSecret = strings.TrimSpace(getenv("DASHBOARD_CLIENT_SECRET"))
	c.BotStatus = strings.TrimSpace(getenv("BOT_STATUS"))
	if c.BotStatus == "" {
		c.BotStatus = "/help"
	}
	return c, nil
}

func validDeniedModule(key string, groups ...string) bool {
	if _, ok := guildmodule.Lookup(key); ok {
		return true
	}
	switch key {
	case "member_logs", "message_logs", "ticket_transcripts", "ticket_no_archive":
		return true
	default:
		if key == "" || len(key) > 80 {
			return false
		}
		for _, allowed := range groups {
			if key == allowed {
				return true
			}
		}
		return false
	}
}

func Snowflake(s string) bool {
	if len(s) < 17 || len(s) > 20 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	n, err := strconv.ParseUint(s, 10, 64)
	return err == nil && n > 0
}
