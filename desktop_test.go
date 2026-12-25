package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"personal-discord-bot/internal/config"
)

func TestDesktopDataDirectory(t *testing.T) {
	bin := t.TempDir()
	bot := filepath.Join(bin, "discord-bot.exe")
	if output, err := exec.CommandContext(t.Context(), "go", "build", "-ldflags", "-X main.releaseVersion=v1.1.0", "-o", bot, ".").CombinedOutput(); err != nil {
		t.Fatalf("build desktop: %v\n%s", err, output)
	}
	for _, mode := range []string{"default", "custom"} {
		t.Run(mode, func(t *testing.T) {
			home, cwd := t.TempDir(), t.TempDir()
			dir := filepath.Join(home, "discord-bot")
			switch runtime.GOOS {
			case "windows":
				dir = filepath.Join(home, "DiscordBot")
			case "darwin":
				dir = filepath.Join(home, "Library", "Application Support", "DiscordBot")
			}
			args := []string{"-check"}
			if mode == "custom" {
				dir = filepath.Join(cwd, "my bot")
				args = []string{"--data-dir", "my bot", "-check"}
			}
			legacy := map[string]string{}
			for _, old := range []string{bin, cwd} {
				if err := os.MkdirAll(filepath.Join(old, "data"), 0700); err != nil {
					t.Fatal(err)
				}
				legacy[filepath.Join(old, ".env")] = "DISCORD_TOKEN=legacy\n"
				legacy[filepath.Join(old, "data", "bot.db")] = "old database"
			}
			for path, data := range legacy {
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			check := func(env ...string) (string, error) {
				cmd := exec.CommandContext(t.Context(), bot, args...)
				cmd.Dir = cwd
				cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "LOCALAPPDATA=" + home, "XDG_DATA_HOME=" + home}
				cmd.Env = append(cmd.Env, env...)
				output, err := cmd.CombinedOutput()
				return string(output), err
			}
			if output, err := check(); err == nil || !strings.Contains(output, config.ErrCredentials.Error()) {
				t.Fatalf("first start should require credentials: %v\n%s", err, output)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatalf("expected empty data directory: %v %v", entries, err)
			}
			if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DISCORD_TOKEN=fixture\nDB_PATH=selected.db\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if output, err := check(); err != nil || !strings.Contains(output, "selected.db") {
				t.Fatalf("restart: %v\n%s", err, output)
			}
			if output, err := check("DISCORD_TOKEN=fixture"); err != nil || !strings.Contains(output, "selected.db") {
				t.Fatalf("token override changed data directory: %v\n%s", err, output)
			}
			args = append(args, "-env-file=")
			if output, err := check(); err != nil || !strings.Contains(output, "selected.db") {
				t.Fatalf("empty env-file changed data directory: %v\n%s", err, output)
			}
			for path, data := range legacy {
				if got, err := os.ReadFile(path); err != nil || string(got) != data {
					t.Errorf("changed %s: %v", path, err)
				}
			}
		})
	}
}

func TestExclusiveDataLock(t *testing.T) {
	dir := t.TempDir()
	lock, err := lockDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := lockDirectory(dir); err == nil {
		other.Close()
		t.Fatal("concurrent update")
	}
	lock.Close()
	again, err := lockDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
}

func TestReadOnlyLockStopsUpdateBeforeDownload(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DB_PATH", "")
	t.Setenv("DISCORD_TOKEN", "")
	path := filepath.Join(dir, ".discord-bot.lock")
	if err := os.WriteFile(path, []byte("original"), 0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0600)
	if file, err := os.OpenFile(path, os.O_RDWR, 0); err == nil {
		file.Close()
		t.Skip("account can override read-only permissions")
	}
	if err := desktopUpgrade(t.Context(), []string{"update"}, dir, filepath.Join(dir, "bot")); !os.IsPermission(err) {
		t.Fatalf("expected update to stop at the lock: %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "original" {
		t.Fatal("lock file modified")
	}
}
