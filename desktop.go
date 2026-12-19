package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/storage"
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

func dataCandidates(paths ...string) ([]string, error) {
	var found []string
	for _, p := range paths {
		if slices.Contains(found, p) {
			continue
		}
		for _, name := range []string{".env", "data/bot.db", "data/bot.db-wal", "data/bot.db-shm", "data/bot.db-journal"} {
			info, err := os.Lstat(filepath.Join(p, name))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("expected regular file %s", filepath.Join(p, name))
			}
			found = append(found, p)
			break
		}
	}
	return found, nil
}

// Copy to a new directory only. The old installation remains the recovery copy.
func importLegacy(src, dest string) error {
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return fmt.Errorf("destination already exists: %s", dest)
	}
	env := filepath.Join(src, ".env")
	cfg, err := config.LoadFile(env)
	if err != nil {
		return err
	}
	if !filepath.IsLocal(cfg.DBPath) {
		return errors.New("custom DB_PATH outside this folder: use --data-dir with the original folder")
	}
	if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dest), ".discord-import-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	data, err := os.ReadFile(env)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(stage, ".env"), data, 0600); err != nil {
		return err
	}
	if err = storage.BackupDatabase(filepath.Join(src, cfg.DBPath), filepath.Join(stage, cfg.DBPath)); err != nil {
		return err
	}
	return os.Rename(stage, dest)
}

func chooseDataDir(home, cwd, exeDir string, ask func() (string, error)) (string, error) {
	paths, err := dataCandidates(home, cwd, exeDir)
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return home, nil
	}
	if len(paths) == 1 && paths[0] == home {
		return home, nil
	}
	if ask == nil {
		return "", errors.New("พบข้อมูลเดิม เลือกโฟลเดอร์ด้วย --data-dir PATH")
	}
	fmt.Println("พบข้อมูลเดิม เลือกหมายเลขโฟลเดอร์ กด Enter เพื่อยกเลิก")
	for n, p := range paths {
		fmt.Printf("%d) %s\n", n+1, p)
	}
	choice, err := ask()
	if err != nil {
		return "", err
	}
	for n, p := range paths {
		if choice != fmt.Sprint(n+1) {
			continue
		}
		if p != home && !slices.Contains(paths, home) {
			fmt.Printf("คัดลอก .env และฐานข้อมูลไป %s โดยเก็บต้นฉบับไว้หรือไม่ (y/n) ", home)
			answer, err := ask()
			if err != nil {
				return "", err
			}
			switch strings.ToLower(answer) {
			case "y":
				if err := importLegacy(p, home); err != nil {
					return "", err
				}
				return home, nil
			case "n":
				return p, nil
			default:
				return "", errors.New("ยกเลิกแล้ว")
			}
		}
		return p, nil
	}
	return "", errors.New("ยกเลิกแล้ว")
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
	case "backup", "restore", "-version", "--version", "-health", "-help", "--help", "-h":
		return run(ctx, args)
	}
	for _, arg := range args {
		if strings.HasPrefix(strings.TrimLeft(arg, "-"), "env-file") {
			return run(ctx, args)
		}
	}
	if service {
		return run(ctx, args)
	}
	if !explicit && releaseVersion != "" && os.Getenv("DISCORD_TOKEN") == "" && os.Getenv("DB_PATH") == "" {
		home, err := userDataDir()
		if err != nil {
			return err
		}
		var ask func() (string, error)
		if interactive() {
			ask = func() (string, error) { return prompt(ctx, false) }
		}
		dir, err = chooseDataDir(home, cwd, filepath.Dir(exe), ask)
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
