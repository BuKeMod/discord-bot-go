package config

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"

	"github.com/joho/godotenv"
)

var credentialLine = regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?DISCORD_(?:TOKEN|GUILD_ID)[ \t]*[=:][^\n]*\n?`)
var tokenLine = regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?DISCORD_TOKEN[ \t]*[=:][^\n]*\n?`)
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// PrepareSetup stages single-server settings in memory. Commit only after Discord accepts them.
func PrepareSetup(token, guild string) (Config, func() error, error) {
	if !tokenPattern.MatchString(token) || !Snowflake(guild) {
		return Config{}, nil, ErrCredentials
	}
	return prepareTokenSetup(token, guild)
}

// PrepareTokenSetup stages a token update while preserving the existing server scope.
// New installs without a legacy guild ID use the token-only multi-guild defaults.
func PrepareTokenSetup(token string) (Config, func() error, error) {
	if !tokenPattern.MatchString(token) {
		return Config{}, nil, ErrCredentials
	}
	return prepareTokenSetup(token, "")
}

func prepareTokenSetup(token, legacyGuild string) (Config, func() error, error) {
	if info, err := os.Lstat(".env"); err == nil && (!info.Mode().IsRegular() || info.Mode().Perm()&0200 == 0) {
		return Config{}, nil, errors.New(".env ต้องเป็นไฟล์ปกติที่เขียนได้")
	}
	original, err := os.ReadFile(".env")
	if err != nil && !os.IsNotExist(err) {
		return Config{}, nil, err
	}
	values, err := godotenv.Unmarshal(string(original))
	if err != nil {
		return Config{}, nil, errors.New("ตรวจรูปแบบ .env ก่อนตั้งค่าใหม่")
	}
	values["DISCORD_TOKEN"] = token
	if legacyGuild != "" {
		values["DISCORD_GUILD_ID"] = legacyGuild
	}
	remaining := tokenLine.ReplaceAllString(string(original), "")
	if legacyGuild != "" {
		remaining = credentialLine.ReplaceAllString(string(original), "")
		remaining = fmt.Sprintf("DISCORD_GUILD_ID=%s\n", legacyGuild) + remaining
	}
	next := fmt.Sprintf("DISCORD_TOKEN=%s\n", token) + remaining
	parsed, err := godotenv.Unmarshal(next)
	if err != nil || !maps.Equal(values, parsed) {
		return Config{}, nil, errors.New("กรุณาแก้ .env ด้วยตนเองเพื่อรักษาค่าเดิม")
	}
	if err := validateFileConfigKeys(parsed); err != nil {
		return Config{}, nil, err
	}
	cfg, err := parseFileValues(parsed)
	if err != nil {
		return Config{}, nil, err
	}
	return cfg, func() error {
		current, err := os.ReadFile(".env")
		if (err != nil && !os.IsNotExist(err)) || string(current) != string(original) {
			return errors.New(".env ถูกเปลี่ยนระหว่างตั้งค่า กรุณาลองอีกครั้ง")
		}
		return saveSettings(next)
	}, nil
}

func saveSettings(contents string) error {
	f, err := os.CreateTemp(".", ".env.*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(contents)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), ".env")
}
