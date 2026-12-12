package features

import (
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
)

func TestPrivilegedIntentsRequireOptIn(t *testing.T) {
	privileged := discordgo.IntentsGuildMembers | discordgo.IntentsMessageContent
	for _, tt := range []struct {
		name string
		cfg  config.Config
		want discordgo.Intent
	}{
		{name: "first run"},
		{name: "welcome", cfg: config.Config{WelcomeEnabled: true}, want: discordgo.IntentsGuildMembers},
		{name: "member logs", cfg: config.Config{MemberLogsEnabled: true}, want: discordgo.IntentsGuildMembers},
		{name: "message logs", cfg: config.Config{MessageLogsEnabled: true}, want: discordgo.IntentsMessageContent},
		{name: "ticket transcripts", cfg: config.Config{TicketTranscriptsEnabled: true}, want: discordgo.IntentsMessageContent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			registry, err := New(feature.Dependencies{Config: tt.cfg})
			if err != nil {
				t.Fatal(err)
			}
			if got := registry.Intents() & privileged; got != tt.want {
				t.Fatalf("got privileged intents %v, want %v", got, tt.want)
			}
		})
	}
}
