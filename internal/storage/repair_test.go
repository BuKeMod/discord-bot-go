package storage

import (
	"path/filepath"
	"testing"
)

func TestRepairOnlyChangesPreviewedSetting(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	s.ConfigureGuilds([]string{"a", "b"}, map[string][]string{"b": {"tickets", "member_logs"}}, nil)
	for _, g := range []string{"a", "b"} {
		if err := s.SetLogChannel(ctx, g, "all", "lost"); err != nil {
			t.Fatal(err)
		}
		if err := s.SetLogChannel(ctx, g, "ticket", "lost"); err != nil {
			t.Fatal(err)
		}
		if err := s.SetTicketConfig(ctx, g, "category", "role"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.NextTicketNumber(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetWelcome(ctx, "a", Welcome{"lost", "keep template"}); err != nil {
		t.Fatal(err)
	}
	for _, v := range [][3]string{{"welcome_channel", "lost", "welcome"}, {"ticket_category", "category", "other"}, {"ticket_support_role", "role", "support"}} {
		if err := s.RepairSetting(ctx, "a", v[0], v[1], v[2]); err != nil {
			t.Fatal(err)
		}
		if err := s.RepairSetting(ctx, "a", v[0], v[1], "stale"); err == nil {
			t.Fatal("overwrote a concurrent edit", v)
		}
	}
	for _, key := range []string{"log:ticket", "log:member", "ticket_support_role", "unknown"} {
		if err := s.RepairSetting(ctx, "b", key, "lost", "new"); err == nil {
			t.Fatal("restricted repair", key)
		}
	}
	if err := s.RepairSetting(ctx, "a", "ticket_support_role", "support", "a"); err == nil {
		t.Fatal("accepted everyone")
	}
	if w, err := s.Welcome(ctx, "a"); err != nil || w != (Welcome{"welcome", "keep template"}) {
		t.Fatal(w, err)
	}
	for _, g := range []string{"a", "b"} {
		want := TicketConfig{Category: "category", SupportRole: "role", CategoryID: "category", SupportRoleID: "role", ArchivePolicy: "unconfigured", TicketCounter: 1}
		if g == "a" {
			want.Category, want.CategoryID = "other", "other"
			want.SupportRole, want.SupportRoleID = "support", "support"
		}
		if got, err := s.GetTicketConfig(ctx, g); err != nil || got != want {
			t.Fatal(g, got, err)
		}
		logs, err := s.AllLogChannels(ctx, g)
		if err != nil || len(logs) != 5 {
			t.Fatal(logs, err)
		}
		for k, id := range logs {
			want := "lost"
			if id != want {
				t.Fatal(g, k, id)
			}
		}
	}
}
