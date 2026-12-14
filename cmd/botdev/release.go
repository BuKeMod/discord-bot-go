package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

var versionPattern = regexp.MustCompile(`^(dev|v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*))$`)

func release(args []string) error {
	flags := flag.NewFlagSet("release", flag.ContinueOnError)
	version := flags.String("version", "dev", "dev or a stable tag such as v1.2.3")
	out := flags.String("out", "bin/releases", "Parent directory for version folders")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || !versionPattern.MatchString(*version) {
		return errors.New("use release -version vX.Y.Z or dev")
	}
	dest := filepath.Join(*out, *version)
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("%s already exists, choose a different -out directory", dest)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := invoke(exec.Command("go", "run", "./cmd/featuregen", "-check")); err != nil {
		return err
	}
	common, err := releaseFiles()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(*out, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(*out, ".stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	var sums strings.Builder
	for _, platform := range []string{"windows", "linux", "darwin"} {
		for _, arch := range []string{"amd64", "arm64"} {
			binary := binaryName(platform, arch)
			path := filepath.Join(stage, binary)
			if err := compileBot(path, platform, arch, *version); err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), binary)
			ext := ".tar.gz"
			if platform == "windows" {
				ext = ".zip"
			}
			if platform == "linux" {
				binary = "bin/" + binary
			}
			files := []entry{{binary, data, 0755}}
			for _, f := range common {
				if platform == "linux" || !strings.Contains(f.name, "/") || strings.HasPrefix(f.name, "docs/") {
					files = append(files, f)
				}
			}
			name := fmt.Sprintf("discord-bot-%s-%s-%s%s", *version, platform, arch, ext)
			body, err := archive(files, platform == "windows")
			if err != nil {
				return err
			}
			if err = os.WriteFile(filepath.Join(stage, name), body, 0644); err != nil {
				return err
			}
			fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(body), name)
			fmt.Println("Packaged", name)
		}
	}
	if err = os.WriteFile(filepath.Join(stage, "SHA256SUMS"), []byte(sums.String()), 0644); err != nil {
		return err
	}
	if err = os.Rename(stage, dest); err != nil {
		return err
	}
	fmt.Println("Release files:", dest)
	return nil
}

type entry struct {
	name string
	data []byte
	mode os.FileMode
}

// Only these files may accompany a binary. Never recurse into a working tree.
func releaseFiles() ([]entry, error) {
	var files []entry
	for _, name := range []string{"README.md", "setup-preview.svg", "LICENSE", ".env.example",
		"docs/installation.md", "docs/usage.md", "docs/maintenance.md", "docs/development.md",
		"scripts/install.sh", "scripts/update.sh", "scripts/get.sh", "deploy/discord-bot.service"} {
		info, err := os.Lstat(name)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected regular file %s", name)
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		if name == ".env.example" {
			values, err := godotenv.Unmarshal(string(data))
			if err != nil || values["DISCORD_TOKEN"] != "" || values["DISCORD_GUILD_ID"] != "" {
				return nil, errors.New("expected blank credentials in .env.example")
			}
			for _, line := range strings.Split(string(data), "\n") {
				if strings.Contains(line, "DISCORD_TOKEN") && line != "DISCORD_TOKEN=" {
					return nil, errors.New("unexpected token assignment in .env.example")
				}
			}
		}
		mode := os.FileMode(0644)
		if strings.HasSuffix(name, ".sh") {
			mode = 0755
		}
		files = append(files, entry{name, data, mode})
	}
	return files, nil
}

// Fixed ordering, modes and timestamps keep checkout metadata out of checksums.
func archive(files []entry, windows bool) ([]byte, error) {
	var buf bytes.Buffer
	if windows {
		w := zip.NewWriter(&buf)
		for _, f := range files {
			h := &zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)}
			h.SetMode(f.mode)
			dst, err := w.CreateHeader(h)
			if err != nil {
				return nil, err
			}
			if _, err = dst.Write(f.data); err != nil {
				return nil, err
			}
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
	} else {
		gz := gzip.NewWriter(&buf)
		w := tar.NewWriter(gz)
		for _, f := range files {
			if err := w.WriteHeader(&tar.Header{Name: f.name, Mode: int64(f.mode), Size: int64(len(f.data)), Typeflag: tar.TypeReg}); err != nil {
				return nil, err
			}
			if _, err := w.Write(f.data); err != nil {
				return nil, err
			}
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		if err := gz.Close(); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}
