package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"personal-discord-bot/internal/storage"
)

// databaseMaintenance implements the standalone backup and restore commands.
func databaseMaintenance(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: backup -db PATH -out PATH | restore -from PATH -out PATH")
	}
	switch args[0] {
	case "backup":
		flags := flag.NewFlagSet("backup", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		dbPath := flags.String("db", "", "SQLite database path")
		outPath := flags.String("out", "", "new backup path")
		if err := flags.Parse(args[1:]); err != nil {
			return fmt.Errorf("usage: backup -db PATH -out PATH: %w", err)
		}
		if flags.NArg() != 0 || *dbPath == "" || *outPath == "" {
			return errors.New("usage: backup -db PATH -out PATH")
		}
		return storage.BackupDatabase(*dbPath, *outPath)
	case "restore":
		flags := flag.NewFlagSet("restore", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		fromPath := flags.String("from", "", "SQLite backup path")
		outPath := flags.String("out", "", "new database path")
		if err := flags.Parse(args[1:]); err != nil {
			return fmt.Errorf("usage: restore -from PATH -out PATH: %w", err)
		}
		if flags.NArg() != 0 || *fromPath == "" || *outPath == "" {
			return errors.New("usage: restore -from PATH -out PATH")
		}
		return storage.RestoreDatabase(*fromPath, *outPath)
	default:
		return errors.New("usage: backup -db PATH -out PATH | restore -from PATH -out PATH")
	}
}
