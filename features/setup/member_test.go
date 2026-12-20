package setup_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	choose "personal-discord-bot/features/Fun_choose"
	coin "personal-discord-bot/features/Fun_coinflip"
	roll "personal-discord-bot/features/Fun_roll"
	avatar "personal-discord-bot/features/Utility_avatar"
	"personal-discord-bot/features/ping"
	"personal-discord-bot/internal/feature"
)

func TestMemberCommandsFromUsabilityReport(t *testing.T) {
	d := feature.Dependencies{}
	reg, err := feature.New(choose.New(d), coin.New(d), roll.New(d), avatar.New(d), ping.New(d))
	if err != nil {
		t.Fatal(err)
	}
	s, _ := discordgo.New("Bot fixture")
	s.Client = &http.Client{Transport: api(func(req *http.Request) string {
		if !strings.HasSuffix(req.URL.Path, "/users/123") {
			t.Fatal(req.URL.Path)
		}
		return `{"id":"123","username":"Member","avatar":"testavatar"}`
	})}
	run := func(t *testing.T, name string, opts ...*discordgo.ApplicationCommandInteractionDataOption) (string, *discordgo.MessageEmbed) {
		t.Helper()
		ctx, out := feature.ContextWithResponse(t.Context())
		i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", Type: discordgo.InteractionApplicationCommand, Member: &discordgo.Member{User: &discordgo.User{ID: "123"}}, Data: discordgo.ApplicationCommandInteractionData{Name: name, Options: opts}}}
		text, e := reg.Execute(ctx, s, i)
		if e != nil {
			t.Fatal(e)
		}
		return text, out.Embed
	}
	t.Run("avatar", func(t *testing.T) {
		_, e := run(t, "avatar")
		if e == nil || e.Image == nil || !strings.Contains(e.Image.URL, "testavatar") || !strings.Contains(e.Description, e.Image.URL) {
			t.Fatal(e)
		}
	})
	t.Run("ping", func(t *testing.T) {
		_, e := run(t, "ping")
		if e == nil || len(e.Fields) < 2 || !strings.Contains(e.Fields[0].Name, "เวลาตอบกลับ") {
			t.Fatal(e)
		}
	})
	t.Run("coinflip", func(t *testing.T) {
		v, _ := run(t, "coinflip")
		if v != "🪙 หัว" && v != "🪙 ก้อย" {
			t.Fatal(v)
		}
	})
	for _, n := range []int{1, 2, 25, 26} {
		choices := strings.Split("ABCDEFGHIJKLMNOPQRSTUVWXYZ", "")[:n]
		v, e := run(t, "choose", &discordgo.ApplicationCommandInteractionDataOption{Name: "choices", Type: discordgo.ApplicationCommandOptionString, Value: strings.Join(choices, " | ")})
		if n == 1 || n == 26 {
			if e == nil || !strings.Contains(e.Title, "ข้อมูลไม่ถูกต้อง") {
				t.Error(n, v)
			}
			continue
		}
		found := false
		for _, c := range choices {
			if v == "🎯 "+c {
				found = true
			}
		}
		if !found {
			t.Error(n, v)
		}
	}
	for _, bounds := range [][2]float64{{1, 6}, {10, 5}} {
		_, e := run(t, "roll", &discordgo.ApplicationCommandInteractionDataOption{Name: "min", Type: discordgo.ApplicationCommandOptionInteger, Value: bounds[0]}, &discordgo.ApplicationCommandInteractionDataOption{Name: "max", Type: discordgo.ApplicationCommandOptionInteger, Value: bounds[1]})
		if e == nil || strings.Contains(e.Title, "ข้อมูลไม่ถูกต้อง") != (bounds[0] > bounds[1]) {
			t.Error(bounds, e)
		}
	}
}
