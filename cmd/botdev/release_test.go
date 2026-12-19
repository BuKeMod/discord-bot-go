package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestReleaseVersion(t *testing.T) {
	for value, ok := range map[string]bool{"dev": true, "v1.2.3": true, "v0.0.0": true, "v01.2.3": false, "1.0": false, "../v1.2.3": false, "v1.0.0 -X other": false} {
		if versionPattern.MatchString(value) != ok {
			t.Fatal(value)
		}
	}
}

func TestReleaseFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	write := func(name, body string) {
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"README.md", "setup-preview.svg", "LICENSE", "docs/installation.md", "docs/usage.md", "docs/maintenance.md", "docs/development.md", "scripts/install.sh", "scripts/update.sh", "scripts/get.sh", "deploy/discord-bot.service"} {
		write(name, "fixture")
	}
	write(".env", "private")
	write("data/bot.db", "private")
	write(".env.example", "DISCORD_TOKEN=private\nDISCORD_TOKEN=\n")
	if _, err := releaseFiles(); err == nil {
		t.Fatal("accepted token")
	}
	write(".env.example", "DISCORD_TOKEN=\nDISCORD_GUILD_ID=\n")
	files, err := releaseFiles()
	if err != nil || len(files) != 12 {
		t.Fatal(err, len(files))
	}
	for _, f := range files {
		if bytes.Contains(f.data, []byte("private")) {
			t.Fatal(f.name)
		}
	}
	for _, windows := range []bool{false, true} {
		a, err := archive(files, windows)
		if err != nil {
			t.Fatal(err)
		}
		b, err := archive(files, windows)
		if err != nil || !bytes.Equal(a, b) {
			t.Fatal("unstable archive", err)
		}
	}
}
