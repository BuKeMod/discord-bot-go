package utility_party

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/storage"
)

type worker struct {
	repo  *repository
	store *storage.Store
	botID string
	done  chan struct{}
}

func (w *worker) start(ctx context.Context, s *discordgo.Session) error {
	w.done = make(chan struct{})
	go func() {
		defer close(w.done)
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				w.recoverPublishing(ctx, s)
				w.checkExpired(ctx, s)
				w.refreshPendingCards(ctx, s)
			}
		}
	}()
	return nil
}

func (w *worker) stop() {
	if w.done != nil {
		<-w.done
	}
}

func (w *worker) checkExpired(ctx context.Context, s *discordgo.Session) {
	now := time.Now().Unix()
	expired, err := w.repo.getExpiredParties(ctx, now)
	if err != nil {
		slog.Error("party worker fetch expired failed", "error", err)
		return
	}

	for _, p := range expired {
		if ctx.Err() != nil {
			return
		}

		if err := w.expireParty(ctx, s, p.ID, now); err != nil {
			slog.Warn("party expiry incomplete", "id", p.ID)
		}
	}
}

func (w *worker) permitted(ctx context.Context, guild string) bool {
	return w.store.IsModuleEnabled(ctx, guild, "party")
}

func (w *worker) expireParty(ctx context.Context, s *discordgo.Session, id, now int64) error {
	unlock := w.repo.lockParty(id)
	defer unlock()
	p, err := w.repo.getParty(ctx, id)
	if err != nil || p == nil || !w.permitted(ctx, p.GuildID) {
		return err
	}
	changed, err := w.repo.markExpired(ctx, id, now)
	if err != nil || !changed || p.ChannelID == "" || p.MessageID == "" {
		return err
	}
	members, err := w.repo.getMembers(ctx, id)
	if err != nil {
		return err
	}
	mainCount := 0
	for _, m := range members {
		if m.Role == "main" {
			mainCount++
		}
	}
	return sendPartyNotice(ctx, s, p.ChannelID, fmt.Sprintf("⏰ ตี้ **%s** ของ <@%s> หมดเวลารับสมัครแล้ว (รวบรวมได้ %d/%d คน)", p.Game, p.HostID, mainCount, p.MaxPlayers), p.HostID)
}

func (w *worker) refreshPendingCards(ctx context.Context, s *discordgo.Session) {
	ids, err := w.repo.workIDs(ctx, "SELECT party_id FROM utility_party_card_updates ORDER BY party_id")
	if err != nil {
		slog.Warn("party card queue unavailable")
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if err := w.refreshCard(ctx, s, id); err != nil {
			slog.Warn("party card update pending", "id", id)
		}
	}
}

func (w *worker) refreshCard(ctx context.Context, s *discordgo.Session, id int64) error {
	unlock := w.repo.lockParty(id)
	defer unlock()
	p, err := w.repo.getParty(ctx, id)
	if err != nil || p == nil || !w.permitted(ctx, p.GuildID) {
		return err
	}
	members, err := w.repo.getMembers(ctx, id)
	if err != nil {
		return err
	}
	embeds := []*discordgo.MessageEmbed{buildPartyEmbed(p, members)}
	components := buildPartyComponents(id, !p.accepting(time.Now().Unix()))
	_, err = s.ChannelMessageEditComplex(&discordgo.MessageEdit{Channel: p.ChannelID, ID: p.MessageID, Embeds: &embeds, Components: &components}, discordgo.WithContext(ctx))
	if err != nil {
		var rest *discordgo.RESTError
		if !errors.As(err, &rest) || rest.Response == nil || rest.Response.StatusCode != 404 || rest.Message == nil || (rest.Message.Code != 10008 && rest.Message.Code != 10003) {
			return err
		}
	}
	return w.repo.clearCardUpdate(ctx, id)
}

func (w *worker) recoverPublishing(ctx context.Context, s *discordgo.Session) {
	ids, err := w.repo.workIDs(ctx, "SELECT id FROM utility_parties WHERE status='publishing' ORDER BY id")
	if err != nil {
		slog.Warn("party publication queue unavailable")
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if err := w.recoverParty(ctx, s, id); err != nil {
			slog.Warn("party publication pending", "id", id)
		}
	}
}

func (w *worker) recoverParty(ctx context.Context, s *discordgo.Session, id int64) error {
	unlock := w.repo.lockParty(id)
	defer unlock()
	p, err := w.repo.getParty(ctx, id)
	if err != nil || p == nil || p.Status != "publishing" || !w.permitted(ctx, p.GuildID) {
		return err
	}
	before := ""
	for page := 0; page < 5; page++ {
		messages, err := s.ChannelMessages(p.ChannelID, 100, before, "", "", discordgo.WithContext(ctx))
		if err != nil {
			return err
		}
		for _, msg := range messages {
			if isPublishedPartyCard(msg, w.botID, p) {
				return w.repo.setMessageID(ctx, id, msg.ID)
			}
		}
		if len(messages) < 100 {
			if p.ExpiresAt > 0 && time.Now().Unix() >= p.ExpiresAt {
				return w.repo.discardPublishing(ctx, id)
			}
			return nil
		}
		last := messages[len(messages)-1]
		if last == nil || last.ID == "" || last.ID == before {
			return errors.New("invalid party channel history")
		}
		if !last.Timestamp.IsZero() && last.Timestamp.Unix() < p.CreatedAt {
			if p.ExpiresAt > 0 && time.Now().Unix() >= p.ExpiresAt {
				return w.repo.discardPublishing(ctx, id)
			}
			return nil
		}
		before = last.ID
	}
	return nil
}

func isPublishedPartyCard(msg *discordgo.Message, botID string, p *Party) bool {
	if msg == nil || botID == "" || msg.Author == nil || msg.Author.ID != botID || msg.ChannelID != p.ChannelID || msg.ID == "" {
		return false
	}
	prefix := fmt.Sprintf("Party ID: #%d •", p.ID)
	for _, embed := range msg.Embeds {
		if embed != nil && embed.Footer != nil && strings.HasPrefix(embed.Footer.Text, prefix) {
			return true
		}
	}
	return false
}
