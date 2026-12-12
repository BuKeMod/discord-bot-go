package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/bwmarrin/discordgo"
	"golang.org/x/term"
	"personal-discord-bot/internal/config"
)

var releaseVersion string

func printVersion() {
	version := "dev"
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		version = info.Main.Version
	}
	if releaseVersion != "" {
		version = releaseVersion
	}
	fmt.Printf("discord-bot %s (%s/%s, %s)\n", version, runtime.GOOS, runtime.GOARCH, runtime.Version())
}

func interactive() bool {
	return os.Getenv("NOTIFY_SOCKET") == "" && term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func prompt(ctx context.Context, secret bool) (string, error) {
	fd := int(os.Stdin.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return "", err
	}
	defer term.Restore(fd, state)
	result := make(chan string, 1)
	go func() {
		var line string
		var err error
		if secret {
			var b []byte
			b, err = term.ReadPassword(fd)
			fmt.Println()
			line = string(b)
		} else {
			line, err = bufio.NewReader(os.Stdin).ReadString('\n')
		}
		if err != nil {
			line = ""
		}
		result <- strings.TrimSpace(line)
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case line := <-result:
		if line == "" {
			return "", errors.New("ยกเลิกแล้ว ยังไม่ได้บันทึก")
		}
		return line, nil
	}
}

func setup(ctx context.Context, read func(context.Context, bool) (string, error)) (config.Config, func() error, error) {
	if os.Getenv("DISCORD_TOKEN") != "" || os.Getenv("DISCORD_GUILD_ID") != "" || os.Getenv("MULTI_GUILD") != "" {
		return config.Config{}, nil, errors.New("พบค่าจาก environment ให้แก้ DISCORD_TOKEN และ DISCORD_GUILD_ID ที่นั่น หรือล้างค่าก่อนใช้ -setup")
	}
	fmt.Println("ตั้งค่าบอทสำหรับเซิร์ฟเวอร์เดียว กด Enter เว้นว่างเพื่อยกเลิก")
	fmt.Println("เปิด https://discord.com/developers/applications เลือก Bot แล้วเชิญบอทด้วย bot และ applications.commands")
	fmt.Print("Bot Token (ซ่อนขณะพิมพ์) > ")
	token, err := read(ctx, true)
	if err != nil {
		return config.Config{}, nil, err
	}
	fmt.Println("เปิด Developer Mode ใน Discord แล้วคลิกขวาชื่อเซิร์ฟเวอร์ เลือก Copy Server ID")
	for {
		fmt.Print("Server ID > ")
		id, err := read(ctx, false)
		if err != nil {
			return config.Config{}, nil, err
		}
		if config.Snowflake(id) {
			return config.PrepareSetup(token, id)
		}
		fmt.Println("Server ID ต้องเป็นตัวเลข 17–20 หลัก ลองอีกครั้ง")
	}
}

func discordError(err error, action string) error {
	var rest *discordgo.RESTError
	if errors.As(err, &rest) && rest.Response != nil {
		switch rest.Response.StatusCode {
		case 401:
			return errors.New("Discord ปฏิเสธ Bot Token ตรวจใน Developer Portal แล้วใช้ -setup หรือแก้ DISCORD_TOKEN")
		case 403, 404:
			return errors.New("บอทเข้าเซิร์ฟเวอร์ไม่ได้ ตรวจ Server ID และเชิญบอทด้วย bot และ applications.commands")
		}
		return fmt.Errorf("%s ไม่สำเร็จ (Discord HTTP %d)", action, rest.Response.StatusCode)
	}
	return fmt.Errorf("%s ไม่สำเร็จ ตรวจเครือข่ายแล้วลองอีกครั้ง", action)
}

// SQLite WAL needs write access to both the file and its parent directory.
// Probe without creating the database or running schema migrations.
func checkDatabase(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err == nil {
		if err = f.Close(); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	probe, err := os.CreateTemp(dir, ".db-check-*")
	if err != nil {
		return err
	}
	defer os.Remove(probe.Name())
	return probe.Close()
}

func showIntents(intents discordgo.Intent) {
	if intents&discordgo.IntentsGuildMembers != 0 {
		slog.Info("เปิด Server Members Intent ใน Developer Portal สำหรับ welcome หรือ member logs")
	}
	if intents&discordgo.IntentsMessageContent != 0 {
		slog.Info("เปิด Message Content Intent ใน Developer Portal สำหรับ message logs หรือประวัติ Ticket")
	}
}
