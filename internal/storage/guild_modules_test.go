package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestModuleEnabledDefaultsAndReadErrors(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "modules.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, tc := range []struct {
		module string
		want   bool
	}{{"party", true}, {"roles", false}} {
		got, err := s.ModuleEnabled(ctx, "guild-a", tc.module)
		if err != nil || got != tc.want {
			t.Fatalf("ModuleEnabled(%q) = %v, %v; want %v", tc.module, got, err, tc.want)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if got := s.IsModuleEnabled(ctx, "guild-a", "party"); got {
		t.Fatal("legacy check must fail closed after database close")
	}
	if _, err := s.ModuleEnabled(ctx, "guild-a", "party"); err == nil {
		t.Fatal("expected read error after database close")
	}
}

func TestToggleModuleEnabledUsesEffectiveDefault(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "modules.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.ToggleModuleEnabled(ctx, "guild-a", "party"); err != nil || got {
		t.Fatalf("first toggle = %v, %v; want disabled", got, err)
	}
	if got, err := s.ToggleModuleEnabled(ctx, "guild-a", "roles"); err != nil || !got {
		t.Fatalf("first roles toggle = %v, %v; want enabled", got, err)
	}
}

func TestSetGuildModulesEnabledIsAtomic(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "modules.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SetModuleEnabled(ctx, "guild-a", "moderation", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SQL().ExecContext(ctx, `CREATE TRIGGER reject_party BEFORE INSERT ON guild_modules WHEN NEW.module='party' BEGIN SELECT RAISE(ABORT, 'rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGuildModulesEnabled(ctx, "guild-a", true); err == nil {
		t.Fatal("expected bulk operation to fail")
	}
	got, err := s.ModuleEnabled(ctx, "guild-a", "moderation")
	if err != nil || got {
		t.Fatalf("partial bulk write persisted: moderation=%v err=%v", got, err)
	}
}

func TestRegisteredModuleGroupsUseTheirDefaults(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "dynamic.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.RegisterModules(map[string]bool{"feature.dynamic": true})
	got, err := s.GetGuildModules(ctx, "guild-a")
	if err != nil || !got["feature.dynamic"] {
		t.Fatalf("dynamic defaults = %v, %v", got, err)
	}
	if err := s.SetGuildModulesEnabled(ctx, "guild-a", false); err != nil {
		t.Fatal(err)
	}
	got, err = s.GetGuildModules(ctx, "guild-a")
	if err != nil || got["feature.dynamic"] {
		t.Fatalf("dynamic group not bulk-disabled: %v, %v", got, err)
	}
}

func TestExistingWritersInvalidatePreviouslyDisplayedModuleVersion(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "modules.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	s.RegisterModules(map[string]bool{"registered": true})
	initial, version, err := s.GetGuildModuleVersion(ctx, "guild-a", "registered")
	if err != nil || !initial {
		t.Fatalf("registered default: %v %v", initial, err)
	}
	if err := s.SetModuleEnabled(ctx, "guild-a", "registered", false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGuildModulesEnabled(ctx, "guild-a", true); err != nil {
		t.Fatal(err)
	}
	if changed, _, err := s.SetModuleEnabledAtVersion(ctx, "guild-a", "registered", false, version); changed || !errors.Is(err, ErrStaleModuleVersion) {
		t.Fatalf("older view changed a setting after existing writes: changed=%t err=%v", changed, err)
	}
	if enabled, next, err := s.GetGuildModuleVersion(ctx, "guild-a", "registered"); err != nil || !enabled || next != version+2 {
		t.Fatalf("expected two committed transitions: enabled=%t version=%d err=%v", enabled, next, err)
	}
}

func TestModuleBatchChecksFullKeySetAndRollsBackWrites(t *testing.T) {
	ctx := t.Context()
	s, err := Open(filepath.Join(t.TempDir(), "batch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.RegisterModules(map[string]bool{"a": true, "b": true, "c": true})
	if _, _, err := s.SetModuleBatchAtVersion(ctx, "g", false, []string{"a", "c"}, []ModuleVersion{{Key: "a"}, {Key: "b"}}); !errors.Is(err, ErrModuleBatchMembershipChanged) {
		t.Fatalf("same-size different key set accepted: %v", err)
	}
	if _, err := s.SQL().ExecContext(ctx, `CREATE TRIGGER reject_b BEFORE INSERT ON guild_modules WHEN NEW.module='b' BEGIN SELECT RAISE(ABORT, 'rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SetModuleBatchAtVersion(ctx, "g", false, []string{"a", "b"}, []ModuleVersion{{Key: "a"}, {Key: "b"}}); err == nil {
		t.Fatal("expected batch write failure")
	}
	for _, key := range []string{"a", "b"} {
		on, version, err := s.GetGuildModuleVersion(ctx, "g", key)
		if err != nil || !on || version != 0 {
			t.Fatalf("partial batch persisted for %s: %v/%d %v", key, on, version, err)
		}
	}
}

func TestModuleBatchSkipsAlreadyAtTargetVersion(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "already.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.RegisterModules(map[string]bool{"a": true})
	changed, disabled, err := s.SetModuleBatchAtVersion(t.Context(), "g", true, []string{"a"}, []ModuleVersion{{Key: "a", Version: 99}})
	if err != nil || changed || len(disabled) != 0 {
		t.Fatalf("already-at-target key was not ignored: %v %v %v", changed, disabled, err)
	}
}

func TestModuleBatchRejectsStaleRequiredChangeAtomically(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "batch-stale.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.RegisterModules(map[string]bool{"a": true, "b": true})
	for _, transition := range []struct {
		key     string
		enabled bool
		version int64
	}{{"a", false, 0}, {"a", true, 1}} {
		if changed, _, err := s.SetModuleEnabledAtVersion(t.Context(), "g", transition.key, transition.enabled, transition.version); err != nil || !changed {
			t.Fatalf("prepare version: %v %v", changed, err)
		}
	}
	if _, _, err := s.SetModuleBatchAtVersion(t.Context(), "g", false, []string{"a", "b"}, []ModuleVersion{{Key: "a", Version: 0}, {Key: "b", Version: 0}}); !errors.Is(err, ErrStaleModuleVersion) {
		t.Fatalf("stale required transition accepted: %v", err)
	}
	for _, key := range []string{"a", "b"} {
		on, _, err := s.GetGuildModuleVersion(t.Context(), "g", key)
		if err != nil || !on {
			t.Fatalf("stale batch partially applied %s: %v %v", key, on, err)
		}
	}
}
