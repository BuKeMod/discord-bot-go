package guildsettings

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestSetModuleHonorsOwnerRulesAndNotifiesAfterDisable(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.ConfigureGuilds([]string{"a", "b"}, map[string][]string{"b": {"party"}}, nil)
	var notified []string
	registry, err := feature.New(feature.Module{Name: "party", Group: "party", GroupDisabled: func(g string) { notified = append(notified, g) }})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := SetModule(ctx, store, registry, "b", "party", false); !errors.Is(err, ErrModuleNotAllowed) {
		t.Fatalf("denied group: %v", err)
	}
	if err := SetModule(ctx, store, registry, "c", "party", false); !errors.Is(err, ErrModuleNotAllowed) {
		t.Fatalf("denied guild: %v", err)
	}
	if err := SetModule(ctx, store, registry, "a", "unknown", false); !errors.Is(err, ErrModuleNotAllowed) {
		t.Fatalf("unknown group: %v", err)
	}
	if len(notified) != 0 {
		t.Fatal("notified on failed operation")
	}
	if err := SetModule(ctx, store, registry, "a", "party", false); err != nil {
		t.Fatal(err)
	}
	if len(notified) != 1 || notified[0] != "a" {
		t.Fatalf("notifications: %v", notified)
	}
	enabled, err := store.ModuleEnabled(ctx, "a", "party")
	if err != nil || enabled {
		t.Fatalf("module: %v %v", enabled, err)
	}
}
