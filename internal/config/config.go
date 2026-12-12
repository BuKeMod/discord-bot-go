package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Token, GuildID, DBPath   string
	WelcomeEnabled           bool
	RolesEnabled             bool
	MemberLogsEnabled        bool
	MessageLogsEnabled       bool
	TicketTranscriptsEnabled bool
	GlobalCommands           bool
	MultiGuild               bool
	BotStatus                string
}

var ErrCredentials = errors.New("ต้องระบุ DISCORD_TOKEN และ DISCORD_GUILD_ID สำหรับเซิร์ฟเวอร์เดียว ลองเปิดใน terminal ด้วย -setup หรือกำหนดค่าใน .env")

func Load() (Config, error) {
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
	return parse(lookup)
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
	file, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("read configuration file %s: %w", path, err)
	}
	defer file.Close()
	values, err := godotenv.Parse(file)
	if err != nil {
		return Config{}, fmt.Errorf("invalid .env syntax in %s", path)
	}
	return parse(func(name string) string { return values[name] })
}

func parse(getenv func(string) string) (Config, error) {
	c := Config{Token: strings.TrimSpace(getenv("DISCORD_TOKEN")), GuildID: strings.TrimSpace(getenv("DISCORD_GUILD_ID")), DBPath: getenv("DB_PATH")}
	var err error
	if value := getenv("MULTI_GUILD"); value != "" {
		c.MultiGuild, err = strconv.ParseBool(value)
		if err != nil {
			return c, fmt.Errorf("MULTI_GUILD must be true or false")
		}
	}
	if c.Token == "" {
		return c, ErrCredentials
	}
	if !c.MultiGuild && !Snowflake(c.GuildID) {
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
	} else if c.MultiGuild {
		c.GlobalCommands = true
	}
	if c.MultiGuild && !c.GlobalCommands {
		return c, fmt.Errorf("MULTI_GUILD=true requires GLOBAL_COMMANDS=true")
	}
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
