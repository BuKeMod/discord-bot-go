package commands

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/features"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func TestAdminPanelReportsFailedBulkChange(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "modules.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	reg, err := features.New(feature.Dependencies{Store: store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SQL().Exec(`CREATE TRIGGER fail_bulk BEFORE INSERT ON guild_modules WHEN NEW.module='party' BEGIN SELECT RAISE(ABORT,'private failure'); END`); err != nil {
		t.Fatal(err)
	}
	var reply string
	session, _ := discordgo.New("Bot test")
	session.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		reply = string(body)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, err
	})}
	h := Handler{Registry: reg, Store: store, Config: config.Config{GuildID: "g"}}
	action := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID: "id", Token: "fixture", GuildID: "g", Type: discordgo.InteractionMessageComponent,
		Member: &discordgo.Member{User: &discordgo.User{ID: "admin"}, Permissions: discordgo.PermissionAdministrator},
		Data:   discordgo.MessageComponentInteractionData{CustomID: "module_action_disable_all"},
	}}
	h.Handle(session, action)
	if !strings.Contains(reply, "module_confirm_disable_all") {
		t.Fatalf("missing review step %s", reply)
	}
	action.Data = discordgo.MessageComponentInteractionData{CustomID: "module_confirm_disable_all"}
	h.Handle(session, action)
	if !strings.Contains(reply, "บันทึกการตั้งค่าไม่สำเร็จ") || strings.Contains(reply, "private failure") {
		t.Fatalf("unexpected failure reply %s", reply)
	}
	action.Data = discordgo.MessageComponentInteractionData{CustomID: "module_action_refresh"}
	h.Handle(session, action)
	if !strings.Contains(reply, "ดูแลสมาชิก**: เปิดอยู่") || !strings.Contains(reply, "เลือกรับยศ**: ปิดอยู่") {
		t.Fatalf("unexpected panel after rollback %s", reply)
	}
}

func TestModuleInterception(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	store, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	guildID := "guild-123"
	reg, err := features.New(feature.Dependencies{Store: store})
	if err != nil {
		t.Fatal(err)
	}

	h := &Handler{
		Registry: reg,
		Store:    store,
		Config:   config.Config{MultiGuild: true},
	}

	var capturedBody string
	s, _ := discordgo.New("Bot test")
	s.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		capturedBody = string(b)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}

	disable := func(group string) {
		h.Handle(s, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID: "toggle", Token: "fixture", GuildID: guildID, Type: discordgo.InteractionMessageComponent,
			Member: &discordgo.Member{User: &discordgo.User{ID: "admin"}, Permissions: discordgo.PermissionAdministrator},
			Data:   discordgo.MessageComponentInteractionData{CustomID: "module_toggle_select", Values: []string{group}},
		}})
		if !strings.Contains(capturedBody, "module_set:off:"+group) || !store.IsModuleEnabled(t.Context(), guildID, group) {
			t.Fatal("selection must only preview changes")
		}
		h.Handle(s, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			ID: "confirm", Token: "fixture", GuildID: guildID, Type: discordgo.InteractionMessageComponent,
			Member: &discordgo.Member{User: &discordgo.User{ID: "admin"}, Permissions: discordgo.PermissionAdministrator},
			Data:   discordgo.MessageComponentInteractionData{CustomID: "module_set:off:" + group},
		}})
		capturedBody = ""
	}
	disable("fun")
	// 1. Execute 'roll' command (belongs to 'fun') -> should respond with disabled warning
	rollCmd := &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			ID:    "i1",
			Token: "t1",
			Type:  discordgo.InteractionApplicationCommand,
			Member: &discordgo.Member{
				User: &discordgo.User{ID: "u1"},
			},
			GuildID: guildID,
			Data: discordgo.ApplicationCommandInteractionData{
				Name: "roll",
			},
		},
	}

	h.Handle(s, rollCmd)
	if !strings.Contains(capturedBody, "ซึ่งถูกปิดใช้งานในเซิร์ฟเวอร์นี้โดยผู้ดูแลระบบ") {
		t.Fatalf("expected module disabled message in response, got: %s", capturedBody)
	}

	// 2. Component belonging to party module when party is disabled
	disable("party")
	capturedBody = ""
	partyBtn := &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			ID:    "i2",
			Token: "t2",
			Type:  discordgo.InteractionMessageComponent,
			Member: &discordgo.Member{
				User: &discordgo.User{ID: "u1"},
			},
			GuildID: guildID,
			Data: discordgo.MessageComponentInteractionData{
				CustomID: "party_join_1",
			},
		},
	}
	h.Handle(s, partyBtn)
	if !strings.Contains(capturedBody, "ซึ่งถูกปิดใช้งานในเซิร์ฟเวอร์นี้โดยผู้ดูแลระบบ") {
		t.Fatalf("expected party disabled message in response, got: %s", capturedBody)
	}

	// 3. In another guild where 'fun' is not disabled, 'roll' should defer acknowledgement normally
	capturedBody = ""
	otherGuildCmd := &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			ID:    "i3",
			Token: "t3",
			Type:  discordgo.InteractionApplicationCommand,
			Member: &discordgo.Member{
				User: &discordgo.User{ID: "u1"},
			},
			GuildID: "guild-456",
			Data: discordgo.ApplicationCommandInteractionData{
				Name: "roll",
			},
		},
	}
	h.Handle(s, otherGuildCmd)
	if strings.Contains(capturedBody, "ซึ่งถูกปิดใช้งาน") {
		t.Fatalf("roll should be enabled in guild-456: %s", capturedBody)
	}
}

func TestCommandFailureAudience(t *testing.T) {
	err := &discordgo.RESTError{Response: &http.Response{StatusCode: 403}, ResponseBody: []byte("private details")}
	for _, admin := range []bool{true, false} {
		msg := commandFailure("ticket", err, admin)
		if strings.Contains(msg, "private") || !strings.Contains(msg, "/ticket") || strings.Contains(msg, "/setup") != admin {
			t.Fatal(msg)
		}
	}
	if !strings.Contains(commandFailure("ping", context.DeadlineExceeded, false), "นานเกินไป") {
		t.Fatal("missing timeout hint")
	}
}
