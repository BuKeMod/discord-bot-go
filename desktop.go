package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func userDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(base, "DiscordBot"), nil
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "DiscordBot"), nil
	default:
		base := os.Getenv("XDG_DATA_HOME")
		if !filepath.IsAbs(base) {
			base = filepath.Join(home, ".local", "share")
		}
		return filepath.Join(base, "discord-bot"), nil
	}
}

func launch(ctx context.Context, args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, e := filepath.EvalSymlinks(exe); e == nil {
		exe = resolved
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	dir := cwd
	explicit := len(args) > 0 && args[0] == "--data-dir"
	if explicit {
		if len(args) < 2 || args[1] == "" {
			return errors.New("usage: --data-dir PATH [options]")
		}
		dir, err = filepath.Abs(args[1])
		if err != nil {
			return err
		}
		args = args[2:]
	}
	command := ""
	if len(args) > 0 {
		command = args[0]
	}
	service := runtime.GOOS == "linux" && exe == "/opt/discord-bot/discord-bot"
	if command == "rollback" && (len(args) != 2 || args[1] != "--yes") {
		return errors.New("การย้อนรุ่นจะแทนที่โปรแกรม การตั้งค่า และข้อมูลใหม่ทั้งหมด หากยืนยันใช้ rollback --yes")
	}
	if service && (command == "update" || command == "rollback") {
		params := []string{"/opt/discord-bot/get.sh", "--update"}
		if command == "rollback" {
			params = []string{"/opt/discord-bot/scripts/update.sh", "--rollback", "--yes"}
		} else if len(args) == 2 && args[1] == "--require-provenance" {
			params = append(params, "--require-provenance")
		} else if len(args) != 1 {
			return errors.New("offline systemd updates use scripts/update.sh --binary PATH")
		}
		cmd := exec.CommandContext(ctx, "bash", params...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	switch command {
	case "status", "backup", "restore", "reset", "-version", "--version", "-health", "-help", "--help", "-h":
		return run(ctx, args)
	}
	if service {
		return run(ctx, args)
	}
	// Package and service checks may supply a config relative to the caller.
	// An empty flag must never select the caller's directory for bot data.
	if !explicit && command == "-check" {
		for i, arg := range args {
			key, value, inline := strings.Cut(arg, "=")
			if key != "-env-file" && key != "--env-file" {
				continue
			}
			if !inline && i+1 < len(args) {
				value = args[i+1]
			}
			if value != "" {
				return run(ctx, args)
			}
		}
	}
	if !explicit && releaseVersion != "" {
		dir, err = userDataDir()
		if err != nil {
			return err
		}
	}
	if command == "update" || command == "rollback" {
		return desktopUpgrade(ctx, args, dir, exe)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err = os.Chdir(dir); err != nil {
		return err
	}
	if command != "-check" && command != "-doctor" && command != "-plan" && command != "-register" {
		lock, err := lockDirectory(dir)
		if err != nil {
			return err
		}
		defer lock.Close()
	}
	fmt.Println("โฟลเดอร์ข้อมูล", dir)
	return run(ctx, args)
}

func lockDirectory(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, ".discord-bot.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = exclusiveLock(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("หยุดบอทหรือรอการอัปเดตเดิมก่อน: %w", err)
	}
	return f, nil
}
