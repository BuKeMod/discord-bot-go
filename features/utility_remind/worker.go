package remind

import (
	"context"
	"errors"
	"fmt"
	"github.com/bwmarrin/discordgo"
	"log/slog"
	"time"
)

func (w *service) start(ctx context.Context, s *discordgo.Session) error {
	if w.repo == nil {
		return fmt.Errorf("remind requires SQLite")
	}
	if err := w.repo.migrate(ctx); err != nil {
		return err
	}
	w.done = make(chan struct{})
	go func() {
		defer close(w.done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			w.deliverBatch(ctx, s)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return nil
}
func (w *service) stop() {
	if w.done != nil {
		<-w.done
	}
}
func (w *service) deliverBatch(ctx context.Context, s *discordgo.Session) {
	for n := 0; n < 20; n++ {
		if ctx.Err() != nil {
			return
		}
		j, err := w.repo.claim(ctx, w.guild, time.Now().Unix())
		if err != nil {
			slog.Error("reminder claim failed", "error", err)
			return
		}
		if j == nil {
			return
		}
		sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		channel, sendErr := s.UserChannelCreate(j.User, discordgo.WithContext(sendCtx))
		if sendErr == nil {
			if channel == nil || channel.ID == "" {
				sendErr = errors.New("missing reminder DM channel")
			} else {
				started, err := w.repo.startSend(sendCtx, j, time.Now().Unix())
				if err != nil {
					cancel()
					slog.Warn("reminder delivery policy check failed", "id", j.ID)
					return
				}
				if !started {
					cancel()
					continue
				}
				_, sendErr = s.ChannelMessageSendComplex(channel.ID, &discordgo.MessageSend{Content: fmt.Sprintf("⏰ เตือนที่คุณตั้งไว้ <t:%d:F>\n%s", j.Due, j.Message), AllowedMentions: &discordgo.MessageAllowedMentions{}}, discordgo.WithContext(sendCtx), discordgo.WithRestRetries(0))
			}
		}
		cancel()
		if ctx.Err() != nil {
			return
		}
		if sendErr == nil {
			err = w.repo.complete(ctx, *j)
		} else {
			var rest *discordgo.RESTError
			var rateLimit discordgo.RateLimitError
			rejected := errors.As(sendErr, &rest) && rest.Response != nil && rest.Response.StatusCode >= 400 && rest.Response.StatusCode < 500 && rest.Response.StatusCode != 408
			permanent := rejected && rest.Response.StatusCode != 429
			if j.Status == "sending" && !rejected && !errors.As(sendErr, &rateLimit) {
				err = w.repo.markUnknown(ctx, *j)
			} else {
				err = w.repo.retry(ctx, *j, time.Now().Unix(), permanent)
			}
			// Avoid writing private reminder text or REST response bodies into logs.
			slog.Warn("reminder delivery failed", "id", j.ID, "attempt", j.Attempts, "permanent", permanent)
		}
		if err != nil {
			slog.Error("reminder state update failed", "id", j.ID, "error", err)
			return
		}
	}
}
