package storage_test

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"personal-discord-bot/internal/storage"
)

func TestGuildModuleRestrictionsPersistAndIsolateGuilds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.db")
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	store.ConfigureGuilds(nil, nil, nil)
	if err := store.SetGuildModuleRestriction(ctx, "owner", "guild-a", "moderation", true); err != nil {
		t.Fatal(err)
	}
	if store.GroupAllowed("guild-a", "moderation") || !store.GroupAllowed("guild-b", "moderation") {
		t.Fatal("restriction did not apply to exactly Guild A")
	}
	if err := store.SetModuleEnabled(ctx, "guild-a", "moderation", false); err == nil || !strings.Contains(err.Error(), "restricted") {
		t.Fatalf("conflicting Discord setting succeeded: %v", err)
	}
	if err := store.SetModuleEnabled(ctx, "guild-b", "moderation", false); err != nil {
		t.Fatalf("Guild B was affected: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.ConfigureGuilds(nil, nil, nil)
	if store.GroupAllowed("guild-a", "moderation") {
		t.Fatal("restriction was lost after reopen")
	}
	if err := store.SetGuildModuleRestriction(ctx, "owner", "guild-a", "moderation", false); err != nil {
		t.Fatal(err)
	}
	if !store.GroupAllowed("guild-a", "moderation") {
		t.Fatal("unrestriction did not take effect")
	}
	var audit int
	if err := store.SQL().QueryRow("SELECT COUNT(*) FROM guild_module_restriction_audit WHERE actor='owner' AND guild='guild-a' AND module='moderation'").Scan(&audit); err != nil || audit != 2 {
		t.Fatalf("audit rows=%d err=%v", audit, err)
	}
	if err := store.SetGuildModuleRestriction(ctx, "owner", "guild-a", "moderation", false); err != nil {
		t.Fatal(err)
	}
	if err := store.SQL().QueryRow("SELECT COUNT(*) FROM guild_module_restriction_audit").Scan(&audit); err != nil || audit != 2 {
		t.Fatalf("no-op created audit row: %d %v", audit, err)
	}
}

func TestGuildModuleRestrictionAndAuditCommitAtomically(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.SQL().Exec(`CREATE TRIGGER reject_owner_audit BEFORE INSERT ON guild_module_restriction_audit BEGIN SELECT RAISE(ABORT,'audit unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	err = store.SetGuildModuleRestriction(context.Background(), "owner", "guild-a", "moderation", true)
	if err == nil {
		t.Fatal("expected audit failure")
	}
	if !store.GroupAllowed("guild-a", "moderation") {
		t.Fatal("restriction survived failed atomic audit")
	}
	var count int
	if err := store.SQL().QueryRow("SELECT COUNT(*) FROM guild_module_restriction_audit").Scan(&count); err != nil || count != 0 {
		t.Fatalf("audit rows=%d err=%v", count, err)
	}
}

func TestLegacyPolicyMustPreserveExistingSQLiteRestrictions(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	if err := store.SetGuildModuleRestriction(ctx, "owner", "guild-a", "moderation", true); err != nil {
		t.Fatal(err)
	}
	store.ConfigureGuilds(nil, map[string][]string{"guild-a": {"party"}}, nil)
	if err := store.ValidateLegacyRestrictions(ctx); err == nil || !strings.Contains(err.Error(), "guild-a:moderation") {
		t.Fatalf("unsafe legacy configuration accepted: %v", err)
	}
	store2, err := storage.Open(filepath.Join(t.TempDir(), "other.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()
	if err := store2.SetGuildModuleRestriction(ctx, "owner", "guild-a", "moderation", true); err != nil {
		t.Fatal(err)
	}
	store2.ConfigureGuilds(nil, map[string][]string{"guild-a": {"moderation"}}, nil)
	if err := store2.ValidateLegacyRestrictions(ctx); err != nil {
		t.Fatalf("equivalent legacy restriction rejected: %v", err)
	}
}

func TestConcurrentRestrictionAndSettingChangeSerialize(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	if err := store.SetModuleEnabled(ctx, "guild-a", "moderation", true); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	var policyErr, settingErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		policyErr = store.SetGuildModuleRestriction(ctx, "owner", "guild-a", "moderation", true)
	}()
	go func() {
		defer wg.Done()
		<-start
		settingErr = store.SetModuleEnabled(ctx, "guild-a", "moderation", false)
	}()
	close(start)
	wg.Wait()
	if policyErr != nil {
		t.Fatal(policyErr)
	}
	var enabled int
	if err := store.SQL().QueryRow("SELECT enabled FROM guild_modules WHERE guild=? AND module=?", "guild-a", "moderation").Scan(&enabled); err != nil {
		t.Fatal(err)
	}
	if settingErr == nil && enabled != 0 {
		t.Fatalf("successful setting was not committed before policy: enabled=%d", enabled)
	}
	if settingErr != nil && enabled != 1 {
		t.Fatalf("rejected setting changed configured state: enabled=%d err=%v", enabled, settingErr)
	}
	if store.GroupAllowed("guild-a", "moderation") {
		t.Fatal("owner restriction is not active after concurrent writes")
	}
	if err := store.SetModuleEnabled(ctx, "guild-a", "moderation", true); err == nil {
		t.Fatal("setting after restriction succeeded")
	}
}
