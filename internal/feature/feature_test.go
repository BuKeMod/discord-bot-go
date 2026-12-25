package feature

import (
	"context"
	"github.com/bwmarrin/discordgo"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAuthorizationAndDuplicateNames(t *testing.T) {
	admin := int64(discordgo.PermissionAdministrator)
	called := false
	command := Command{Definition: &discordgo.ApplicationCommand{Name: "admin", DefaultMemberPermissions: &admin}, Execute: func(context.Context, *discordgo.Session, *discordgo.InteractionCreate) (string, error) {
		called = true
		return "ok", nil
	}}
	r, err := New(Module{Name: "a", Commands: []Command{command}})
	if err != nil {
		t.Fatal(err)
	}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionApplicationCommand, Member: &discordgo.Member{}, Data: discordgo.ApplicationCommandInteractionData{Name: "admin"}}}
	if _, err = r.Execute(context.Background(), nil, i); err != nil || called {
		t.Fatal("unauthorized handler called", err)
	}
	i.Member.Permissions = admin
	if _, err = r.Execute(context.Background(), nil, i); err != nil || !called {
		t.Fatal("admin rejected", err)
	}
	if _, err = New(Module{Name: "a", Commands: []Command{command}}, Module{Name: "b", Commands: []Command{command}}); err == nil {
		t.Fatal("duplicate command accepted")
	}
	if _, err = New(Module{Name: "a"}, Module{Name: "a"}); err == nil {
		t.Fatal("duplicate module accepted")
	}
}

func TestZeroPermissionsRequireAdmin(t *testing.T) {
	zero := int64(0)
	d := &discordgo.ApplicationCommand{DefaultMemberPermissions: &zero}
	if CanUse(d, &discordgo.Member{}) {
		t.Fatal("zero-permission command must be admin-only")
	}
	if !CanUse(d, &discordgo.Member{Permissions: discordgo.PermissionAdministrator}) {
		t.Fatal("admin rejected")
	}
}

func TestCatalogLookupFeature(t *testing.T) {
	module := Module{Name: "dynamic-feature", Descriptor: Descriptor{ID: "feature.dynamic", Name: "Dynamic", Description: "A dynamic feature", Category: "Utility", Keywords: []string{"dynamic"}, DefaultEnabled: true}}
	r, err := New(module)
	if err != nil {
		t.Fatal(err)
	}
	catalog := r.Catalog()
	if len(catalog) != 1 || catalog[0].Descriptor.ID != "feature.dynamic" {
		t.Fatalf("unexpected catalog: %#v", catalog)
	}
	got, ok := r.LookupFeature("feature.dynamic")
	if !ok || got.Name != module.Name {
		t.Fatalf("lookup = %#v, %v", got, ok)
	}
	if _, ok := r.LookupFeature("unknown"); ok {
		t.Fatal("unknown feature found")
	}
}

func TestRegistryRejectsAmbiguousOrUnsafeToggleGroups(t *testing.T) {
	a := Module{Name: "a", Group: "plugin", Descriptor: Descriptor{ID: "one", Name: "One", DefaultEnabled: true}}
	b := Module{Name: "b", Group: "plugin", Descriptor: Descriptor{ID: "two", Name: "Two"}}
	for _, modules := range [][]Module{{a, b}, {b, a}} {
		if _, err := New(modules...); err == nil {
			t.Error("accepted a shared key without central group metadata")
		}
	}
	for _, key := range []string{" ", "bad:key", strings.Repeat("x", 81), "message_logs", "member_logs", "ticket_no_archive", "ticket_transcripts"} {
		a.Group = key
		if _, err := New(a); err == nil {
			t.Errorf("accepted unsafe or reserved group %q", key)
		}
	}
}

func TestFeatureIDsMustBeUnique(t *testing.T) {
	_, err := New(Module{Name: "first", Descriptor: Descriptor{ID: "shared"}}, Module{Name: "second", Descriptor: Descriptor{ID: "shared"}})
	if err == nil {
		t.Fatal("duplicate feature ID accepted")
	}
}

func TestFeatureIDMustFitProviderRoute(t *testing.T) {
	for _, id := range []string{strings.Repeat("x", 81), "bad:id", "ticket_no_archive"} {
		if _, err := New(Module{Name: "bad", Descriptor: Descriptor{ID: id}}); err == nil {
			t.Fatalf("accepted unsafe/reserved ID %q", id)
		}
	}
}

type featureRoundTrip func(*http.Request) *http.Response

func (f featureRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
func responseSession() *discordgo.Session {
	s, _ := discordgo.New("Bot token")
	s.Client = &http.Client{Transport: featureRoundTrip(func(r *http.Request) *http.Response {
		return &http.Response{StatusCode: 204, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}
	})}
	return s
}

func TestExecuteComponentCentralAdminGuardAndPublicTicketFlow(t *testing.T) {
	called := false
	handler := func(context.Context, *discordgo.Session, *discordgo.InteractionCreate) (bool, error) {
		called = true
		return true, nil
	}
	r, err := New(Module{Name: "admin", ComponentPrefix: "admin:", ComponentHandler: handler, AdminComponents: true}, Module{Name: "ticket", ComponentPrefix: "ticket_create:", ComponentHandler: handler})
	if err != nil {
		t.Fatal(err)
	}
	unauthorized := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "i", AppID: "a", Token: "t", GuildID: "g", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{}, Data: discordgo.MessageComponentInteractionData{CustomID: "admin:edit"}}}
	if err := r.ExecuteComponent(context.Background(), responseSession(), unauthorized); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("admin component reached handler without administrator permission")
	}
	public := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ID: "j", AppID: "a", Token: "t", GuildID: "g", Type: discordgo.InteractionMessageComponent, Member: &discordgo.Member{}, Data: discordgo.MessageComponentInteractionData{CustomID: "ticket_create:open"}}}
	if err := r.ExecuteComponent(context.Background(), responseSession(), public); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("public ticket component was blocked")
	}
}

func TestDynamicFeatureGetsToggleGroupFromDescriptor(t *testing.T) {
	r, err := New(Module{Name: "dynamic", Descriptor: Descriptor{ID: "feature.dynamic", DefaultEnabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	m, ok := r.LookupFeature("feature.dynamic")
	if !ok || m.Group != "feature.dynamic" || !m.Descriptor.DefaultEnabled {
		t.Fatalf("normalized module = %#v, %v", m, ok)
	}
}
