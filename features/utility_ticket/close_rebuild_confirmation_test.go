package utility_ticket

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestConfirmedArchiveRebuildRunsAfterFreshValidation(t *testing.T) {
	discord := &ticketDiscord{}
	h, s, _ := ticketFixture(t, discord)
	ctx := t.Context()
	if err := h.Store.CloseTicket(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", ChannelID: "c", Member: &discordgo.Member{User: &discordgo.User{ID: "admin"}, Permissions: discordgo.PermissionAdministrator}}}
	messages, latest, err := readTranscript(ctx, s, "c")
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := h.Store.GetTicket(ctx, "c")
	if err != nil || ticket == nil {
		t.Fatalf("ticket: %+v, %v", ticket, err)
	}
	target, _, err := h.destination(ctx, s, ticket)
	if err != nil {
		t.Fatal(err)
	}
	token := h.issueRebuildConfirmation(i, archiveCheckpoint{}, transcriptDigest(messages), latest, target)
	if token == "" {
		t.Fatal("could not issue test confirmation")
	}
	if err := h.confirmArchiveRebuild(ctx, s, i, token); err != nil {
		t.Fatalf("confirmed rebuild was rejected: %v", err)
	}
	h.workers.Wait()
	closed, err := h.Store.GetTicket(ctx, "c")
	if err != nil || closed == nil || closed.Status != "closed" {
		t.Fatalf("ticket did not close after rebuild: %+v, %v", closed, err)
	}
	checkpoint, err := h.archiveCheckpoint(ctx, "c")
	if err != nil || !checkpoint.archived || checkpoint.destination != target || discord.sends.Load() != 1 {
		t.Fatalf("rebuild did not complete at %s: checkpoint=%+v uploads=%d err=%v", target, checkpoint, discord.sends.Load(), err)
	}
}
