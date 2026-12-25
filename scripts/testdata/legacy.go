// Executed inside the pinned v1.0.0 source tree by verify_upgrade.py.
package main

import (
	"context"
	"os"
	party "personal-discord-bot/features/Utility_party"
	voice "personal-discord-bot/features/Voice_activity"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	ctx, cancel := context.WithCancel(context.Background())
	s, err := storage.Open(os.Args[1])
	check(err)
	defer s.Close()
	d := feature.Dependencies{Store: s}
	for _, m := range []feature.Module{party.New(d), voice.New(d)} {
		check(m.Start(ctx, nil))
		defer m.Stop()
	}
	defer cancel()
	check(s.SetTicketConfig(ctx, "g", "category", "support"))
	n, err := s.NextTicketNumber(ctx, "g")
	check(err)
	check(s.CreateTicket(ctx, "room", "g", "owner", n, 123))
	check(s.SetLogChannel(ctx, "g", "ticket", "archive"))
	_, err = s.SQL().Exec(`
 INSERT INTO voice_activity VALUES ('g','owner',120,123),('other','owner',45,123);
 INSERT INTO utility_parties (guild_id,channel_id,message_id,host_id,game,created_at,expires_at)
 VALUES ('g','lobby','card','owner','game',123,4102444800);
 INSERT INTO utility_party_members VALUES(1,'owner','main',123);`)
	check(err)
}
