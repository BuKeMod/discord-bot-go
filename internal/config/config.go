package config

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	BotOwnerID                               string
	Token, DBPath                            string
	DashboardClientID, DashboardClientSecret string
	WelcomeEnabled                           bool
	RolesEnabled                             bool
	MemberLogsEnabled                        bool
	MessageLogsEnabled                       bool
	TicketTranscriptsEnabled                 bool
	GlobalCommands                           bool
	BotStatus                                string
	Warnings                                 []string
}

// HasMessageContent reports whether the running bot has the privileged intent needed to read ticket transcripts.
func (c Config) HasMessageContent() bool { return c.TicketTranscriptsEnabled || c.MessageLogsEnabled }

var ErrCredentials = errors.New("ต้องระบุ DISCORD_TOKEN ใน environment หรือไฟล์ .env")

var retiredGuildKeys = []string{"DISCORD_GUILD_ID", "MULTI_GUILD", "BOT_ALLOWED_GUILDS"}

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
	if _, ok := os.LookupEnv("BOT_DENIED_MODULES"); ok {
		return Config{}, retiredDeniedModulesError()
	}
	if err := validateDeniedModules(values); err != nil {
		return Config{}, err
	}
	if err := validateFileConfigKeys(values); err != nil {
		return Config{}, err
	}
	if err := validateRetiredGuildKeys(values); err != nil {
		return Config{}, err
	}
	if err := validateRetiredGuildEnvironment(); err != nil {
		return Config{}, err
	}
	c, err := parseScope(lookup, groups...)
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

// RejectDeniedModuleSource prevents interactive setup from prompting or saving while the retired source remains.
func RejectDeniedModuleSource(path string) error {
	if _, ok := os.LookupEnv("BOT_DENIED_MODULES"); ok {
		return retiredDeniedModulesError()
	}
	values, err := readOptional(path)
	if err != nil {
		return err
	}
	return validateDeniedModules(values)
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
	if err := validateDeniedModules(values); err != nil {
		return Config{}, err
	}
	if _, ok := os.LookupEnv("BOT_DENIED_MODULES"); ok {
		return Config{}, retiredDeniedModulesError()
	}
	if err := validateFileConfigKeys(values); err != nil {
		return Config{}, err
	}
	if err := validateRetiredGuildKeys(values); err != nil {
		return Config{}, err
	}
	if err := validateRetiredGuildEnvironment(); err != nil {
		return Config{}, err
	}
	c, err := parseFileValues(values, groups...)
	c.Warnings = fileWarnings(values)
	return c, err
}

func validateDeniedModules(values map[string]string) error {
	if _, ok := values["BOT_DENIED_MODULES"]; ok {
		return retiredDeniedModulesError()
	}
	return nil
}

func retiredDeniedModulesError() error {
	return errors.New("BOT_DENIED_MODULES is no longer supported; before starting, use `discord-bot policy set -db <path> -actor <owner-id> -guild <guild-id> -group <group-key> -restricted true|false` for every prior restriction, verify each reported audit entry with `discord-bot policy list -db <path>`, then remove BOT_DENIED_MODULES from the process environment and selected config file")
}

// Warn about possible misspellings while allowing additional deployment settings.
func fileWarnings(values map[string]string) []string {
	var warnings []string
	for key := range values {
		switch key {
		case "DISCORD_TOKEN", "DISCORD_GUILD_ID", "DB_PATH", "WELCOME_ENABLED",
			"MEMBER_LOGS_ENABLED", "MESSAGE_LOGS_ENABLED", "TICKET_TRANSCRIPTS_ENABLED",
			"ROLES_ENABLED", "GLOBAL_COMMANDS", "MULTI_GUILD", "BOT_STATUS",
			"BOT_ALLOWED_GUILDS":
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
				case "DISCORD_GUILD_ID", "BOT_ALLOWED_GUILDS":
					// Recognized keys in these namespaces.
				default:
					return fmt.Errorf("unknown configuration key %s", key)
				}
			}
		}
	}
	return nil
}

func validateRetiredGuildKeys(values map[string]string) error {
	for _, key := range retiredGuildKeys {
		if _, ok := values[key]; ok {
			return retiredGuildKeyError(key)
		}
	}
	return nil
}

func validateRetiredGuildEnvironment() error {
	for _, key := range retiredGuildKeys {
		if _, ok := os.LookupEnv(key); ok {
			return retiredGuildKeyError(key)
		}
	}
	return nil
}

func retiredGuildKeyError(key string) error {
	return fmt.Errorf("%s is no longer supported; remove it from the environment and selected .env file. The bot now serves every guild invited with DISCORD_TOKEN", key)
}

func parseFileValues(values map[string]string, groups ...string) (Config, error) {
	if err := validateRetiredGuildKeys(values); err != nil {
		return Config{}, err
	}
	if err := validateDeniedModules(values); err != nil {
		return Config{}, err
	}
	return parseScope(func(name string) string { return values[name] }, groups...)
}
func parseScope(getenv func(string) string, groups ...string) (Config, error) {
	c := Config{Token: strings.TrimSpace(getenv("DISCORD_TOKEN")), DBPath: getenv("DB_PATH")}
	var err error
	if c.Token == "" {
		return c, ErrCredentials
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
	} else {
		c.GlobalCommands = true
	}
	if !c.GlobalCommands {
		return c, fmt.Errorf("GLOBAL_COMMANDS=false is unsupported; remove it or set it to true for public multi-guild commands")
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
