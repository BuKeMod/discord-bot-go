package guildsettings

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestModuleSearchMatchesAnyFieldAndExplainsOneHitPerGroup(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := feature.Text("rsvp", "party", "join", "ok")
	m.Descriptor = feature.Descriptor{ID: "event.join", Name: "ลงชื่อ", Description: "เข้าร่วมกิจกรรม", Keywords: []string{"Squad"}, Category: "Team Games"}
	reg, err := feature.New(m, feature.Module{Name: "Other", Group: "party"}, feature.Module{Name: "Welcome", Group: "welcome"})
	if err != nil {
		t.Fatal(err)
	}
	for query, reason := range map[string]string{
		"นัดเล่น":                     "ชื่อกลุ่ม",
		"aRTy":                        "คีย์กลุ่ม",
		"ลงชื่อ":                      "ลงชื่อ",
		"evenT.J":                     "ID",
		"กิจกรรม":                     "คำอธิบาย",
		"quaD":                        "คีย์เวิร์ด",
		"Games":                       "หมวด",
		"/RSVP":                       "คำสั่ง",
		"rsv":                         "คำสั่ง",
		"  missing  \t Other  squad ": "Other",
	} {
		groups, err := SelectModules(t.Context(), store, reg, "g", ModuleFilter{Search: query})
		if err != nil || len(groups) != 1 || groups[0].Key != "party" || !strings.Contains(groups[0].Match, reason) {
			t.Errorf("%q: expected party matching %q, got %+v, %v", query, reason, groups, err)
		}
	}
	groups, err := SelectModules(t.Context(), store, reg, "g", ModuleFilter{Search: "welcome ลงชื่อ squad"})
	if err != nil || len(groups) != 2 || groups[0].Key != "party" || groups[1].Key != "welcome" {
		t.Fatal(groups, err)
	}
}

func TestToggleGroupsUseStableMetadataAndStoreDefaults(t *testing.T) {
	a := feature.Module{Name: "a", Group: "party", Descriptor: feature.Descriptor{Name: "Alpha", Category: "Other"}}
	b := feature.Module{Name: "b", Group: "party", Descriptor: feature.Descriptor{Name: "Bravo", Category: "Games"}}
	always := feature.Module{Name: "admin", Group: "party", AlwaysEnabled: true}
	solo := feature.Module{Name: "solo", Descriptor: feature.Descriptor{ID: "new", Name: "Solo", Description: "Standalone", Category: "Tools", DefaultEnabled: true}}
	for n, mods := range [][]feature.Module{{a, b, always, solo}, {solo, always, b, a}} {
		reg, err := feature.New(mods...)
		if err != nil {
			t.Fatal(err)
		}
		store, err := storage.Open(filepath.Join(t.TempDir(), "db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { store.Close() })
		store.RegisterModules(map[string]bool{"new": n == 0})
		groups, err := ToggleGroups(t.Context(), store, reg, "g")
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]int{}
		for _, g := range groups {
			seen[g.Key]++
			switch g.Key {
			case "party":
				if g.Name != "นัดเล่นเกม" || g.Description != "สร้างนัดเล่นเกมพร้อมปุ่มเข้าร่วม" || g.HelpHeading != "🎮 นัดเล่นเกม" || len(g.Members) != 2 || g.Members[0].Name != "Alpha" || g.Members[1].Name != "Bravo" {
					t.Fatalf("shared group: %+v", g)
				}
			case "new":
				if g.Name != "Solo" || g.Description != "Standalone" || g.HelpHeading != "Tools" || g.Enabled != (n == 0) {
					t.Fatalf("standalone: %+v", g)
				}
			}
		}
		if seen["party"] != 1 || seen["new"] != 1 || seen["member_logs"] != 0 || seen["message_logs"] != 0 {
			t.Fatal(seen)
		}
	}
}

func TestBlankSearchPreservesCategoryAndStatus(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.ConfigureGuilds(nil, map[string][]string{"g": {"party", "welcome"}}, nil)
	reg, err := feature.New(feature.Module{Name: "A", Group: "party", Descriptor: feature.Descriptor{Category: "Team Games"}}, feature.Module{Name: "B", Group: "welcome"}, feature.Module{Name: "C", Group: "logs", Descriptor: feature.Descriptor{Category: "Team Games"}})
	if err != nil {
		t.Fatal(err)
	}
	groups, err := SelectModules(t.Context(), store, reg, "g", ModuleFilter{Search: " \t ", Category: " TEAM  games ", Status: "Restricted"})
	if err != nil || len(groups) != 1 || groups[0].Key != "party" || groups[0].Allowed || groups[0].Match != "" {
		t.Fatal(groups, err)
	}
}

func TestRegisteredCatalogOmitsEmptyGroupsAndUsesSoloDescriptor(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	reg, err := feature.New(
		feature.Module{Name: "admin", Group: "moderation", AlwaysEnabled: true},
		feature.Module{Name: "welcome", Group: "welcome", Descriptor: feature.Descriptor{ID: "welcome", Name: "Greetings", Description: "Say hello", Category: "Community"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := ToggleGroups(t.Context(), store, reg, "g")
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Name != "Greetings" || groups[0].Description != "Say hello" || groups[0].HelpHeading != "Community" || !groups[0].Enabled {
		t.Fatalf("expected one enabled standalone welcome group, got %d groups", len(groups))
	}
	if err := SetModule(t.Context(), store, reg, "g", "moderation", false); !errors.Is(err, ErrModuleNotAllowed) {
		t.Fatal("allowed toggling an always-enabled feature")
	}
}

func TestLogOptInsResumeOnlyWithConsentIntentAndDestination(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	reg, err := feature.New(feature.Module{Name: "Logs_member", Group: "logs", Intents: discordgo.IntentsGuildMembers}, feature.Module{Name: "Logs_message", Group: "logs"})
	if err != nil {
		t.Fatal(err)
	}
	set := func(key string, on bool) {
		t.Helper()
		if err := SetModule(ctx, store, reg, "g", key, on); err != nil {
			t.Fatal(err)
		}
	}
	check := func(memberState, messageState string) {
		t.Helper()
		groups, err := ToggleGroups(ctx, store, reg, "g")
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range groups {
			if g.Key != "logs" {
				continue
			}
			if len(g.OptIns) != 2 || !g.OptIns[0].Enabled || g.OptIns[0].State != memberState || g.OptIns[1].State != messageState {
				t.Fatalf("opt-ins: %+v", g.OptIns)
			}
			return
		}
		t.Fatal("missing logs")
	}
	set("member_logs", true)
	set("logs", false)
	check("Suspended", "Disabled")
	set("logs", true)
	check("Needs Setup", "Disabled")
	if err := store.SetGeneralLogChannel(ctx, "g", "ch"); err != nil {
		t.Fatal(err)
	}
	check("Enabled", "Disabled")
	set("message_logs", true)
	set("logs", false)
	set("logs", true)
	check("Enabled", "Missing Intent")
}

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

func TestSetModuleAtVersionRejectsStaleRequiredChange(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "versioned.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	registry, err := feature.New(feature.Module{Name: "ticket", Group: "tickets", GroupDisabled: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	_, seenVersion, err := store.GetGuildModuleVersion(t.Context(), "guild", "tickets")
	if err != nil {
		t.Fatal(err)
	}
	if changed, _, err := store.SetModuleEnabledAtVersion(t.Context(), "guild", "tickets", false, seenVersion); err != nil || !changed {
		t.Fatalf("first change: %v %v", changed, err)
	}
	if changed, _, err := store.SetModuleEnabledAtVersion(t.Context(), "guild", "tickets", true, seenVersion+1); err != nil || !changed {
		t.Fatalf("second change: %v %v", changed, err)
	}
	if err := SetModuleAtVersion(t.Context(), store, registry, "guild", "tickets", false, seenVersion); !errors.Is(err, ErrStaleModuleVersion) {
		t.Fatalf("accepted stale needed change: %v", err)
	}
	on, version, err := store.GetGuildModuleVersion(t.Context(), "guild", "tickets")
	if err != nil || !on || version != seenVersion+2 {
		t.Fatalf("state/version after rejected transition: %v/%d %v", on, version, err)
	}
	if err := SetModuleAtVersion(t.Context(), store, registry, "guild", "tickets", true, seenVersion); err != nil {
		t.Fatalf("current-at-target request should be a no-op: %v", err)
	}
}

func TestSetModuleSerializesGuildNotificationsWithoutBlockingOtherGuilds(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "guild-locks.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entered, release := make(chan struct{}, 1), make(chan struct{})
	registry, err := feature.New(feature.Module{Name: "ticket", Group: "tickets", GroupDisabled: func(guild string) {
		if guild == "a" {
			entered <- struct{}{}
			<-release
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	firstDone := make(chan error, 1)
	go func() { firstDone <- SetModuleAtVersion(t.Context(), store, registry, "a", "tickets", false, 0) }()
	<-entered
	sameGuildDone := make(chan error, 1)
	go func() { sameGuildDone <- SetModuleAtVersion(t.Context(), store, registry, "a", "tickets", true, 1) }()
	otherGuildDone := make(chan error, 1)
	go func() { otherGuildDone <- SetModuleAtVersion(t.Context(), store, registry, "b", "tickets", false, 0) }()
	select {
	case err := <-otherGuildDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("another guild waited for the blocked notification")
	}
	select {
	case err := <-sameGuildDone:
		t.Fatalf("same-guild transition passed the notification lock: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := <-sameGuildDone; err != nil {
		t.Fatal(err)
	}
	on, version, err := store.GetGuildModuleVersion(t.Context(), "a", "tickets")
	if err != nil || !on || version != 2 {
		t.Fatalf("final state = %v/%d, %v", on, version, err)
	}
}

func TestBulkPreviewIncludesEveryFilteredPageAndRejectsMembershipChange(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "bulk.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	modules := make([]feature.Module, 0, 12)
	for i := 0; i < 12; i++ {
		key := fmt.Sprintf("bulk%02d", i)
		modules = append(modules, feature.Module{Name: key, Group: key, Descriptor: feature.Descriptor{ID: key, Name: "Bulk group", Description: "bulk selection", DefaultEnabled: true}})
	}
	defaults := make(map[string]bool, len(modules))
	for _, module := range modules {
		defaults[module.Group] = true
	}
	store.RegisterModules(defaults)
	first, err := feature.New(modules...)
	if err != nil {
		t.Fatal(err)
	}
	filter := ModuleFilter{Search: "bulk", Status: "enabled"}
	preview, err := PreviewBulk(t.Context(), store, first, "g", filter, false)
	if err != nil || preview.Matched != 12 || preview.Changing != 12 || len(preview.Changes) != 12 || len(preview.Candidates) != 12 {
		t.Fatalf("preview narrowed selection to a page: %+v %v", preview, err)
	}
	replacement, err := feature.New(
		feature.Module{Name: "bulk00", Group: "bulk00", Descriptor: feature.Descriptor{ID: "bulk00", Name: "Bulk group", Description: "bulk selection", DefaultEnabled: true}},
		feature.Module{Name: "replacement", Group: "replacement", Descriptor: feature.Descriptor{ID: "replacement", Name: "Bulk group", Description: "bulk selection", DefaultEnabled: true}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyBulk(t.Context(), store, replacement, "g", filter, preview, false); !errors.Is(err, ErrBulkMembershipChanged) {
		t.Fatalf("same-size different IDs accepted: %v", err)
	}
}

func TestBulkPreviewRechecksOwnerEligibility(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "bulk-policy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	reg, err := feature.New(
		feature.Module{Name: "alpha", Group: "alpha", Descriptor: feature.Descriptor{ID: "alpha", Name: "Alpha", DefaultEnabled: true}},
		feature.Module{Name: "beta", Group: "beta", Descriptor: feature.Descriptor{ID: "beta", Name: "Beta", DefaultEnabled: true}},
	)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewBulk(t.Context(), store, reg, "g", ModuleFilter{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetGuildModuleRestriction(t.Context(), "owner", "g", "alpha", true); err != nil {
		t.Fatal(err)
	}
	if err := ApplyBulk(t.Context(), store, reg, "g", ModuleFilter{}, preview, false); !errors.Is(err, ErrBulkMembershipChanged) {
		t.Fatalf("changed eligible set accepted: %v", err)
	}
}

func TestBulkAndSingleTransitionsShareGuildNotificationLock(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "bulk-lock.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entered, release := make(chan struct{}, 1), make(chan struct{})
	reg, err := feature.New(
		feature.Module{Name: "alpha", Group: "alpha", Descriptor: feature.Descriptor{ID: "alpha", Name: "Alpha", DefaultEnabled: true}, GroupDisabled: func(string) { entered <- struct{}{}; <-release }},
		feature.Module{Name: "beta", Group: "beta", Descriptor: feature.Descriptor{ID: "beta", Name: "Beta", DefaultEnabled: true}},
	)
	if err != nil {
		t.Fatal(err)
	}
	store.RegisterModules(map[string]bool{"alpha": true, "beta": true})
	preview, err := PreviewBulk(t.Context(), store, reg, "lock-guild", ModuleFilter{}, false)
	if err != nil {
		t.Fatal(err)
	}
	firstDone := make(chan error, 1)
	go func() { firstDone <- SetModuleAtVersion(t.Context(), store, reg, "lock-guild", "alpha", false, 0) }()
	<-entered
	bulkDone := make(chan error, 1)
	go func() { bulkDone <- ApplyBulk(t.Context(), store, reg, "lock-guild", ModuleFilter{}, preview, false) }()
	select {
	case err := <-bulkDone:
		t.Fatalf("bulk change passed the disable notification lock: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := <-bulkDone; err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"alpha", "beta"} {
		if store.IsModuleEnabled(t.Context(), "lock-guild", key) {
			t.Fatalf("%s remained enabled", key)
		}
	}
}

func TestBulkDisableNotifiesOnlyChangedGroupsOnce(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "bulk-notify.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.RegisterModules(map[string]bool{"alpha": true, "beta": true})
	counts := map[string]int{}
	reg, err := feature.New(
		feature.Module{Name: "alpha", Group: "alpha", Descriptor: feature.Descriptor{ID: "alpha", Name: "Alpha", DefaultEnabled: true}, GroupDisabled: func(guild string) { counts[guild+":alpha"]++ }},
		feature.Module{Name: "beta", Group: "beta", Descriptor: feature.Descriptor{ID: "beta", Name: "Beta", DefaultEnabled: true}, GroupDisabled: func(guild string) { counts[guild+":beta"]++ }},
	)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewBulk(t.Context(), store, reg, "notify-guild", ModuleFilter{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyBulk(t.Context(), store, reg, "notify-guild", ModuleFilter{}, preview, false); err != nil {
		t.Fatal(err)
	}
	if err := ApplyBulk(t.Context(), store, reg, "notify-guild", ModuleFilter{}, preview, false); err != nil {
		t.Fatal(err)
	}
	if counts["notify-guild:alpha"] != 1 || counts["notify-guild:beta"] != 1 || counts["notify-guild:"] != 0 {
		t.Fatalf("disable notifications: %#v", counts)
	}
}
