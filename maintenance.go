package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"personal-discord-bot/features"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func databaseReset(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("reset", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	values := make(map[string]string)
	for _, name := range []string{"db", "backup", "confirm"} {
		flags.Func(name, "", func(value string) error {
			if _, ok := values[name]; ok {
				return errors.New("duplicate flag")
			}
			values[name] = value
			return nil
		})
	}
	if flags.Parse(args) != nil || flags.NArg() != 0 || values["db"] == "" || values["backup"] == "" {
		return errors.New("usage: reset -db PATH -backup NEW_PATH -confirm RESET")
	}
	if err := storage.ResetDatabase(ctx, values["db"], values["backup"], values["confirm"]); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "ล้างฐานข้อมูลแล้ว สำเนาที่ตรวจแล้วอยู่ที่ %s\n", values["backup"])
	return nil
}

func databaseStatus(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("status", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	path := flags.String("db", "", "SQLite database path")
	if flags.Parse(args) != nil || flags.NArg() != 0 || *path == "" {
		return errors.New("usage: status -db PATH")
	}
	registry, err := features.New(feature.Dependencies{})
	if err != nil {
		return err
	}
	// The initial baseline starts each installed owner at version 1.
	versions := map[string]int64{"core": 1}
	for _, m := range registry.Catalog() {
		versions[m.Descriptor.ID] = 1
	}
	status, err := storage.DatabaseStatus(*path, versions)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, status)
	return err
}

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
