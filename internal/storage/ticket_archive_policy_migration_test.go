package storage_test

import (
	"path/filepath"
	"testing"

	"personal-discord-bot/features/utility_ticket/schema"
	"personal-discord-bot/internal/storage"
)

func TestTicketArchivePolicyMigrationPreservesDenialsAndOnlyExplicitChoices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ticket-policy.db")
	v1 := storage.Migrations{Module: schema.ID, Steps: schema.Steps()[:1]}
	store, err := storage.OpenBaseline(path, v1)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.SQL().Exec(`
INSERT INTO ticket_config(guild,transcript_channel_id,archive_policy) VALUES
 ('channel','private','archive'),('fallback','','legacy_dm'),('ambiguous','private','archive');
INSERT INTO guild_modules(guild,module,enabled) VALUES
 ('channel','ticket_transcripts',1),('channel','ticket_no_archive',0),
 ('fallback','ticket_transcripts',1),('fallback','ticket_no_archive',0),
 ('ambiguous','ticket_transcripts',0),('ambiguous','ticket_no_archive',0);
INSERT INTO guild_module_restrictions(guild,module,restricted) VALUES
 ('channel','ticket_transcripts',1),('channel','ticket_archive_dm',0);
INSERT INTO guild_module_restriction_audit(actor,changed_at,guild,module,was_restricted,is_restricted)
 VALUES('owner','2026-01-01T00:00:00Z','channel','ticket_transcripts',0,1);`)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.OpenBaseline(path, storage.Migrations{Module: schema.ID, Steps: schema.Steps()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for guild, want := range map[string]string{"channel": "channel", "fallback": "unconfigured", "ambiguous": "unconfigured"} {
		cfg, err := store.GetTicketConfig(t.Context(), guild)
		if err != nil || cfg.ArchivePolicy != want {
			t.Fatalf("%s policy=%q err=%v want %q", guild, cfg.ArchivePolicy, err, want)
		}
	}
	for _, mode := range []string{storage.TicketArchiveChannelRestriction, storage.TicketArchiveDMRestriction} {
		var restricted int
		if err := store.SQL().QueryRow("SELECT restricted FROM guild_module_restrictions WHERE guild='channel' AND module=?", mode).Scan(&restricted); err != nil || restricted != 1 {
			t.Fatalf("legacy denial did not restrict %s: %d %v", mode, restricted, err)
		}
		entry, err := store.GuildModuleRestrictionAuditFor(t.Context(), "channel", mode)
		if err != nil || entry == nil || entry.Actor != "migration:ticket_archive_policy" || !entry.IsRestricted {
			t.Fatal(err)
		}
	}
	allowed, err := store.ArchivePolicyAllowed(t.Context(), "channel", "channel")
	if err != nil || allowed {
		t.Fatalf("migrated owner denial did not block selected choice: %t %v", allowed, err)
	}
	var retired int
	if err := store.SQL().QueryRow("SELECT count(*) FROM guild_module_restrictions WHERE module IN ('ticket_transcripts','ticket_no_archive')").Scan(&retired); err != nil || retired != 0 {
		t.Fatalf("retired restrictions remain active: %d %v", retired, err)
	}
}
