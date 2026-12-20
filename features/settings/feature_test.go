package settings

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
)

type testProvider struct{ rendered int }
type testHealth struct{ calls *int }

func (h testHealth) Check(context.Context, *discordgo.Session, string) feature.HealthReport {
	*h.calls++
	return feature.HealthReport{State: "ok"}
}

func (p *testProvider) Render(context.Context, *discordgo.Session, *discordgo.InteractionCreate) error {
	p.rendered++
	return nil
}
func (p *testProvider) Handle(context.Context, *discordgo.Session, *discordgo.InteractionCreate) error {
	return nil
}

type rt func(*http.Request) (int, string)

func (f rt) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := f(r)
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func TestProviderSelectionDispatchesRender(t *testing.T) {
	p := &testProvider{}
	m := New(feature.Dependencies{})
	target := feature.Module{Name: "target", Descriptor: feature.Descriptor{ID: "target", Name: "Target"}, Settings: p}
	r, err := feature.New(m, target)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := discordgo.New("Bot token")
	s.Client = &http.Client{Transport: rt(func(*http.Request) (int, string) { return http.StatusNoContent, "" })}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", AppID: "a", Token: "t", GuildID: "g", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Data: discordgo.MessageComponentInteractionData{CustomID: "settings:pick", Values: []string{"target"}}}}
	if err := r.ExecuteComponent(context.Background(), s, i); err != nil {
		t.Fatal(err)
	}
	if p.rendered != 1 {
		t.Fatalf("Render calls=%d, want 1", p.rendered)
	}
}

func TestRevokedAdministratorCannotOpenProvider(t *testing.T) {
	p := &testProvider{}
	r, err := feature.New(New(feature.Dependencies{}), feature.Module{Name: "target", Descriptor: feature.Descriptor{ID: "target"}, Settings: p})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := discordgo.New("Bot token")
	s.Client = &http.Client{Transport: rt(func(*http.Request) (int, string) { return http.StatusNoContent, "" })}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", AppID: "a", Token: "t", GuildID: "g", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{Permissions: 0}, Data: discordgo.MessageComponentInteractionData{CustomID: "settings:pick", Values: []string{"target"}}}}
	if err := r.ExecuteComponent(context.Background(), s, i); err != nil {
		t.Fatal(err)
	}
	if p.rendered != 0 {
		t.Fatalf("revoked member reached provider: renders=%d", p.rendered)
	}
}

func TestDoctorPagesCatalogAndChecksOnlyVisibleProviders(t *testing.T) {
	calls := 0
	mods := make([]feature.Module, 221)
	for n := range mods {
		id := fmt.Sprintf("feature.%03d", n+1)
		mods[n] = feature.Module{Name: id, Descriptor: feature.Descriptor{ID: id, Name: id}, Health: testHealth{&calls}}
	}
	r, err := feature.New(mods...)
	if err != nil {
		t.Fatal(err)
	}
	ctx, holder := feature.ContextWithResponse(context.Background())
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "guild", Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "page", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(12)}}}}}
	if err := doctor(ctx, nil, i, r, nil); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("health checks=%d, want one on page 12", calls)
	}
	if holder.Embed == nil || !strings.Contains(holder.Embed.Description, "feature.221") {
		t.Fatalf("last catalog feature missing: %#v", holder.Embed)
	}
}

func TestSettingsPageTwelveSelectsFeature221ThroughRegistry(t *testing.T) {
	provider := &testProvider{}
	mods := make([]feature.Module, 221)
	for n := range mods {
		id := fmt.Sprintf("feature.%03d", n+1)
		mods[n] = feature.Module{Name: id, Descriptor: feature.Descriptor{ID: id, Name: id}, Settings: provider}
	}
	all := append([]feature.Module{New(feature.Dependencies{})}, mods...)
	r, err := feature.New(all...)
	if err != nil {
		t.Fatal(err)
	}
	ctx, holder := feature.ContextWithResponse(context.Background())
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{GuildID: "g", Member: &discordgo.Member{Permissions: discordgo.PermissionAdministrator}, Type: discordgo.InteractionApplicationCommand, Data: discordgo.ApplicationCommandInteractionData{Name: "settings", Options: []*discordgo.ApplicationCommandInteractionDataOption{{Name: "page", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(12)}}}}}
	if _, err := r.Execute(ctx, nil, i); err != nil {
		t.Fatal(err)
	}
	if len(holder.Components) == 0 {
		t.Fatal("settings page has no provider selector")
	}
	menu := holder.Components[0].(discordgo.ActionsRow).Components[0].(discordgo.SelectMenu)
	if len(menu.Options) != 1 || menu.Options[0].Value != "feature.221" {
		t.Fatalf("page 12 providers=%v", menu.Options)
	}
}
