package guildsettings

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
)

type checker func(context.Context, string) feature.HealthReport

func (c checker) Check(ctx context.Context, _ *discordgo.Session, guild string) feature.HealthReport {
	return c(ctx, guild)
}

func TestPageReadinessCountsEnabledMembersAndSeparatesUnknown(t *testing.T) {
	var mods []feature.Module
	for id, state := range map[string]string{"a": "ok", "b": "ok", "c": "ok", "d": "warning", "Logs_message": "ok", "unverified": "error"} {
		mods = append(mods, feature.Module{Name: id, Group: "logs", Health: checker(func(context.Context, string) feature.HealthReport {
			if id == "Logs_message" {
				t.Error("disabled member checked")
			}
			return feature.HealthReport{State: state, Detail: "fix " + id}
		})})
	}
	reg, err := feature.New(mods...)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ids  []string
		want string
	}{
		{[]string{"a", "b", "c", "d", "Logs_message"}, "Partially Ready 3/4"},
		{[]string{"a", "unverified"}, "Unknown 1/2"},
		{[]string{"d"}, "Needs Setup 0/1"},
		{[]string{"a", "b"}, "Ready 2/2"},
	} {
		page := []ToggleGroup{{Toggle: Toggle{Enabled: true, Allowed: true}}}
		page[0].Key = "logs"
		off := Toggle{Allowed: true, State: "Disabled"}
		off.Key = "message_logs"
		page[0].OptIns = []Toggle{off}
		for _, id := range tc.ids {
			page[0].Members = append(page[0].Members, feature.Descriptor{ID: id})
		}
		AssessPage(t.Context(), reg, nil, "g", page, false)
		if page[0].Readiness != tc.want {
			t.Errorf("%v: got %q want %q", tc.ids, page[0].Readiness, tc.want)
		}
		if len(tc.ids) == 5 && page[0].Reports["d"].Detail != "fix d" {
			t.Error("setup reason missing")
		}
	}
}
func TestReadinessExpiresRefreshesAndIsolatesGuilds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		reg, err := feature.New(feature.Module{Name: "one", Group: "fun", Health: checker(func(context.Context, string) feature.HealthReport {
			calls.Add(1)
			return feature.HealthReport{State: "ok"}
		})})
		if err != nil {
			t.Fatal(err)
		}
		check := func(guild string, refresh bool, want int32) {
			page := []ToggleGroup{{Toggle: Toggle{Enabled: true, Allowed: true}, Members: []feature.Descriptor{{ID: "one"}}}}
			AssessPage(t.Context(), reg, nil, guild, page, refresh)
			if calls.Load() != want {
				t.Fatalf("%s calls %d want %d", guild, calls.Load(), want)
			}
		}
		check("a", false, 1)
		time.Sleep(29 * time.Second)
		check("a", false, 1)
		check("b", false, 2)
		time.Sleep(time.Second)
		check("a", false, 3)
		check("a", true, 4)
		check("b", false, 4)
	})
}
func TestCachedPageDoesNotWaitForBusyProviders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		var mods []feature.Module
		for i := range 4 {
			mods = append(mods, feature.Module{Name: fmt.Sprint("item", i), Group: "fun", Health: checker(func(_ context.Context, guild string) feature.HealthReport {
				if guild == "slow" {
					<-release
				}
				return feature.HealthReport{State: "ok"}
			})})
		}
		r, err := feature.New(mods...)
		if err != nil {
			t.Fatal(err)
		}
		page := r.Catalog()
		r.CheckPage(t.Context(), nil, "cached", page, false)
		go r.CheckPage(t.Context(), nil, "slow", page, false)
		synctest.Wait()
		if got := r.CheckPage(t.Context(), nil, "cached", page, false); len(got) != 4 {
			t.Fatalf("cached results lost while other guild is busy: %v", got)
		}
	})
}

func TestPageReadinessBoundsSlowChecksAndHonorsCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var mods []feature.Module
		page := []ToggleGroup{{Toggle: Toggle{Enabled: true, Allowed: true}}}
		for n := range 12 {
			id := fmt.Sprint("slow", n)
			mods = append(mods, feature.Module{Name: id, Group: "fun", Health: checker(func(ctx context.Context, _ string) feature.HealthReport {
				calls.Add(1)
				select {
				case <-ctx.Done():
				case <-time.After(3 * time.Second):
				}
				return feature.HealthReport{State: "ok"}
			})})
			page[0].Members = append(page[0].Members, feature.Descriptor{ID: id})
		}
		reg, err := feature.New(mods...)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		AssessPage(ctx, reg, nil, "a", page, false)
		if calls.Load() != 0 {
			t.Errorf("checked after cancellation")
		}
		start := time.Now()
		AssessPage(t.Context(), reg, nil, "a", page, false)
		if calls.Load() != 4 || time.Since(start) > 2*time.Second || page[0].Readiness != "Unknown 0/12" {
			t.Fatalf("calls %d duration %v state %s", calls.Load(), time.Since(start), page[0].Readiness)
		}
	})
}
