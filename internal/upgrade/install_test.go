package upgrade

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshotAndRollback(t *testing.T) {
	dir := t.TempDir()
	l := Layout{filepath.Join(dir, "bot"), filepath.Join(dir, ".env"), filepath.Join(dir, "bot.db"), filepath.Join(dir, "backups")}
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(path, value string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || string(data) != value {
			t.Fatalf("expected %s at %s: %v", value, path, err)
		}
	}
	for key, path := range l.files() {
		if key != "db-shm" {
			write(path, "pre-"+key)
		}
	}
	prev, err := l.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	newBot := filepath.Join(dir, "new")
	write(newBot, "updated")
	if err = l.Apply(newBot, "", prev); err != nil {
		t.Fatal(err)
	}
	check(l.Binary, "updated")
	write(l.DB, "new-data")
	write(l.Config, "new-config")
	write(l.DB+"-shm", "new-shm")
	undo, err := l.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := l.Previous(); err != nil || got != prev {
		t.Fatal(got, err)
	}
	write(filepath.Join(prev, "db"), "damaged")
	if err := l.Apply("", prev, undo); err == nil {
		t.Fatal("corrupt backup accepted")
	}
	check(l.DB, "new-data")
	check(l.Binary, "updated")
	check(l.Config, "new-config")
	write(filepath.Join(prev, "db"), "pre-db")
	// Force the final pointer publication to fail after all files were swapped.
	pointer := filepath.Join(l.Root, "previous")
	if err := os.Remove(pointer); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(pointer, 0700); err != nil {
		t.Fatal(err)
	}
	if err := l.Apply("", prev, undo); err == nil {
		t.Fatal("expected publish failure")
	}
	check(l.Binary, "updated")
	check(l.DB, "new-data")
	check(l.Config, "new-config")
	if err := os.Remove(pointer); err != nil {
		t.Fatal(err)
	}
	if err = l.Apply("", prev, undo); err != nil {
		t.Fatal(err)
	}
	for key, path := range l.files() {
		if key != "db-shm" {
			check(path, "pre-"+key)
		}
	}
	if _, err := os.Stat(l.DB + "-shm"); !os.IsNotExist(err) {
		t.Fatal("stale sidecar")
	}
	check(filepath.Join(undo, "db"), "new-data")
}
