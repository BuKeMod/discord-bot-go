package feature

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/storage"
)

// BenchmarkMultiGuildCommandsAndEvents measures concurrent registry dispatch
// with real SQLite-backed per-guild module checks. It deliberately uses a
// synthetic command/event pair so the benchmark needs no Discord network.
func BenchmarkMultiGuildCommandsAndEvents(b *testing.B) {
	const guildCount = 8
	ctx := context.Background()
	store, err := storage.Open(b.TempDir() + "/load.sqlite")
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()

	guilds := make([]string, guildCount)
	for i := range guilds {
		guilds[i] = fmt.Sprintf("guild-%02d", i)
		if err := store.SetModuleEnabled(ctx, guilds[i], "utility", true); err != nil {
			b.Fatal(err)
		}
	}

	var failures, elapsed atomic.Int64
	checkGuild := func(guild string) {
		if _, err := store.ModuleEnabled(ctx, guild, "utility"); err != nil {
			failures.Add(1)
		}
	}
	registry, err := New(Module{
		Name:  "load_probe",
		Group: "utility",
		Commands: []Command{{
			Definition: &discordgo.ApplicationCommand{Name: "loadprobe", Description: "benchmark storage check"},
			Execute: func(_ context.Context, _ *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
				checkGuild(i.GuildID)
				return "ok", nil
			},
		}},
		MemberAdd: func(_ *discordgo.Session, e *discordgo.GuildMemberAdd) {
			checkGuild(e.GuildID)
		},
	})
	if err != nil {
		b.Fatal(err)
	}

	interactions := make([]*discordgo.InteractionCreate, guildCount)
	events := make([]*discordgo.GuildMemberAdd, guildCount)
	for i, guild := range guilds {
		interactions[i] = &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
			Type:    discordgo.InteractionApplicationCommand,
			GuildID: guild,
			Member:  &discordgo.Member{User: &discordgo.User{ID: "benchmark-user"}},
			Data:    discordgo.ApplicationCommandInteractionData{Name: "loadprobe"},
		}}
		events[i] = &discordgo.GuildMemberAdd{Member: &discordgo.Member{GuildID: guild}}
	}

	before := store.SQL().Stats()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var latency time.Duration
		index := 0
		for pb.Next() {
			start := time.Now()
			guildIndex := index % guildCount
			if _, err := registry.Execute(ctx, nil, interactions[guildIndex]); err != nil {
				failures.Add(1)
			}
			registry.MemberAdd(nil, events[guildIndex])
			latency += time.Since(start)
			index++
		}
		elapsed.Add(int64(latency))
	})
	b.StopTimer()

	if n := failures.Load(); n != 0 {
		b.Fatalf("registry/storage workload had %d failures", n)
	}
	after := store.SQL().Stats()
	if b.N > 0 {
		b.ReportMetric(float64(after.WaitCount-before.WaitCount)/float64(b.N), "db_waits/op")
		b.ReportMetric(float64(after.WaitDuration-before.WaitDuration)/float64(b.N), "db_wait_ns/op")
		b.ReportMetric(float64(elapsed.Load())/float64(b.N), "latency_ns/pair")
	}
}
