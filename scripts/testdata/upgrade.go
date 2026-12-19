// Exercise the real replacement and rollback layout without a network download.
// v1.0.0 does not have an update subcommand.
package main

import (
	"os"
	"path/filepath"
	"personal-discord-bot/internal/storage"
	"personal-discord-bot/internal/upgrade"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	dir := filepath.Dir(os.Args[1])
	l := upgrade.Layout{Binary: os.Args[1], Config: filepath.Join(dir, ".env"), DB: filepath.Join(dir, "data", "bot.db"), Root: filepath.Join(dir, "backups", "versions")}
	undo, err := l.Snapshot()
	check(err)
	check(l.Apply(os.Args[2], "", undo))
	s, err := storage.Open(l.DB)
	check(err)
	check(s.Close())
}
