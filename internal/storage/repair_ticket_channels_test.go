package storage

import (
	"context"
	"path/filepath"
	"testing"
)

func TestTicketChannelRepairUsesTicketConfigCAS(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "repair.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	ctx := context.Background()
	g := "guild"
	s.ConfigureGuilds([]string{g}, nil, nil)
	if e = s.SetLogChannel(ctx, g, "ticket", "legacy"); e != nil {
		t.Fatal(e)
	}
	if e = s.SaveTicketConfig(ctx, g, TicketConfig{PanelChannelID: "old-panel", TranscriptChannelID: "old-transcript", LogChannelID: "old-log"}); e != nil {
		t.Fatal(e)
	}
	if s.RepairAllowed(g, "log:ticket") {
		t.Fatal("legacy Ticket log must not be repairable")
	}
	if e = s.RepairSetting(ctx, g, "ticket_transcript_channel", "old-transcript", "new-transcript"); e != nil {
		t.Fatal(e)
	}
	c, e := s.GetTicketConfig(ctx, g)
	if e != nil || c.TranscriptChannelID != "new-transcript" || c.PanelChannelID != "old-panel" || c.LogChannelID != "old-log" {
		t.Fatalf("config=%#v err=%v", c, e)
	}
	if e = s.RepairSetting(ctx, g, "ticket_log_channel", "old-log", "new-log"); e != nil {
		t.Fatal(e)
	}
	c, e = s.GetTicketConfig(ctx, g)
	if e != nil || c.LogChannelID != "new-log" || c.TranscriptChannelID != "new-transcript" {
		t.Fatalf("config=%#v err=%v", c, e)
	}
	legacy, e := s.LogChannel(ctx, g, "ticket")
	if e != nil || legacy != "legacy" {
		t.Fatalf("legacy ticket log mutated: %q err=%v", legacy, e)
	}
	if e = s.RepairSetting(ctx, g, "ticket_panel_channel", "old-panel", "new-panel"); e != nil {
		t.Fatal(e)
	}
	if e = s.RepairSetting(ctx, g, "ticket_panel_channel", "old-panel", "stale-replacement"); e == nil {
		t.Fatal("stale compare-and-set should fail")
	}
}
