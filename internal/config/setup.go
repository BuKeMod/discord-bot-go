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
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// PrepareSetup stages single-server settings in memory. Commit only after Discord accepts them.
func PrepareSetup(token, guild string) (Config, func() error, error) {
	if !tokenPattern.MatchString(token) || !Snowflake(guild) {
		return Config{}, nil, ErrCredentials
	}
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
	values["DISCORD_GUILD_ID"] = guild
	next := fmt.Sprintf("DISCORD_TOKEN=%s\nDISCORD_GUILD_ID=%s\n", token, guild) + credentialLine.ReplaceAllString(string(original), "")
	parsed, err := godotenv.Unmarshal(next)
	if err != nil || !maps.Equal(values, parsed) {
		return Config{}, nil, errors.New("กรุณาแก้ .env ด้วยตนเองเพื่อรักษาค่าเดิม")
	}
	cfg, err := parse(func(k string) string { return parsed[k] })
	if err != nil {
		return Config{}, nil, err
	}
	if cfg.MultiGuild {
		return Config{}, nil, errors.New("MULTI_GUILD=true ให้แก้ .env โดยตรง")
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
