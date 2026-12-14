package upgrade

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Layout contains the actual paths, including an explicitly configured SQLite location.
type Layout struct{ Binary, Config, DB, Root string }

func (l Layout) files() map[string]string {
	return map[string]string{"binary": l.Binary, "config": l.Config, "db": l.DB, "db-wal": l.DB + "-wal", "db-shm": l.DB + "-shm", "db-journal": l.DB + "-journal"}
}

type manifest struct {
	DB    string
	Files map[string]string
}

func copyFile(source, target string, mode os.FileMode) (string, error) {
	info, err := os.Lstat(source)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file: %s", source)
	}
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, hash), in)
	if err == nil {
		err = out.Sync()
	}
	if e := out.Close(); err == nil {
		err = e
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), err
}

// Snapshot requires the bot to be stopped and the data-directory lock held.
func (l Layout) Snapshot() (string, error) {
	if err := os.MkdirAll(l.Root, 0700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(l.Root, "snapshot-")
	if err != nil {
		return "", err
	}
	complete := false
	defer func() {
		if !complete {
			os.RemoveAll(dir)
		}
	}()
	meta := manifest{l.DB, map[string]string{}}
	for key, path := range l.files() {
		digest, err := copyFile(path, filepath.Join(dir, key), 0600)
		if os.IsNotExist(err) && strings.HasPrefix(key, "db-") {
			continue
		}
		if err != nil {
			return "", err
		}
		meta.Files[key] = digest
	}
	data, err := json.Marshal(meta)
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0600); err != nil {
		return "", err
	}
	complete = true
	return dir, nil
}

func (l Layout) Previous() (string, error) {
	name, err := os.ReadFile(filepath.Join(l.Root, "previous"))
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(string(name), "snapshot-") || filepath.Base(string(name)) != string(name) {
		return "", errors.New("invalid rollback pointer")
	}
	return filepath.Join(l.Root, string(name)), nil
}

func (l Layout) publish(dir string) error {
	f, err := os.CreateTemp(l.Root, ".pointer-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(filepath.Base(dir))
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(l.Root, "previous"))
}

type replacement struct {
	path, stage, old   string
	existed, installed bool
}

// Apply stages every replacement beside its destination before touching live files.
// A failed publish reverses all renames. Complete snapshots remain available even
// when the OS refuses to put a file back.
func (l Layout) Apply(candidate, restore, undo string) (err error) {
	var meta manifest
	targets := l.files()
	if restore != "" {
		data, e := os.ReadFile(filepath.Join(restore, "manifest.json"))
		if e != nil {
			return e
		}
		if json.Unmarshal(data, &meta) != nil || meta.DB != l.DB {
			return errors.New("invalid snapshot or DB_PATH changed")
		}
	} else {
		targets = map[string]string{"binary": l.Binary}
	}
	var changes []*replacement
	defer func() {
		for i := len(changes) - 1; i >= 0; i-- {
			c := changes[i]
			if err != nil {
				if c.installed {
					if e := os.Remove(c.path); e != nil {
						err = errors.Join(err, e)
					}
				}
				if c.existed {
					if e := os.Rename(c.old, c.path); e != nil {
						err = errors.Join(err, fmt.Errorf("restore failed, snapshot at %s: %w", undo, e))
						continue
					}
				}
			}
			os.RemoveAll(filepath.Dir(c.old))
		}
	}()
	for key, path := range targets {
		source := candidate
		if restore != "" {
			source = filepath.Join(restore, key)
			if meta.Files[key] == "" {
				if !strings.HasPrefix(key, "db-") {
					return errors.New("incomplete rollback snapshot")
				}
				source = ""
			}
		}
		temp, e := os.MkdirTemp(filepath.Dir(path), ".discord-swap-")
		if e != nil {
			return e
		}
		c := &replacement{path: path, old: filepath.Join(temp, "old")}
		changes = append(changes, c)
		if source != "" {
			c.stage = filepath.Join(temp, "next")
			mode := os.FileMode(0600)
			if key == "binary" {
				mode = 0755
			}
			digest, e := copyFile(source, c.stage, mode)
			if e != nil {
				return e
			}
			if restore != "" && digest != meta.Files[key] {
				return fmt.Errorf("damaged snapshot file %s", key)
			}
		}
	}
	for _, c := range changes {
		if e := os.Rename(c.path, c.old); e == nil {
			c.existed = true
		} else if !os.IsNotExist(e) {
			return e
		}
		if c.stage != "" {
			if e := os.Rename(c.stage, c.path); e != nil {
				return e
			}
			c.installed = true
		}
	}
	return l.publish(undo)
}
