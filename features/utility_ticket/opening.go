package utility_ticket

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/bwmarrin/discordgo"
)

type ticketOpening struct {
	number           int
	created, attempt int64
	welcomeStarted   bool
}

func (h *handler) findTicketOpening(ctx context.Context, guild, user string) (*ticketOpening, error) {
	var opening ticketOpening
	err := h.Store.SQL().QueryRowContext(ctx, `SELECT ticket_num,created_at,attempted_at,welcome_started
		FROM ticket_openings WHERE guild=? AND owner_id=?`, guild, user).Scan(&opening.number, &opening.created, &opening.attempt, &opening.welcomeStarted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &opening, err
}

func (h *handler) reserveTicketOpening(ctx context.Context, guild, user string) (*ticketOpening, error) {
	tx, err := h.Store.SQL().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO ticket_config(guild) VALUES(?)`, guild); err != nil {
		return nil, err
	}
	var opening ticketOpening
	err = tx.QueryRowContext(ctx, `SELECT ticket_num,created_at,attempted_at,welcome_started FROM ticket_openings
		WHERE guild=? AND owner_id=?`, guild, user).Scan(&opening.number, &opening.created, &opening.attempt, &opening.welcomeStarted)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.QueryRowContext(ctx, "UPDATE ticket_config SET ticket_counter=ticket_counter+1 WHERE guild=? RETURNING ticket_counter", guild).Scan(&opening.number); err != nil {
			return nil, err
		}
		opening.created = time.Now().Unix()
		_, err = tx.ExecContext(ctx, "INSERT INTO ticket_openings(guild,owner_id,ticket_num,created_at) VALUES(?,?,?,?)", guild, user, opening.number, opening.created)
	}
	if err != nil {
		return nil, err
	}
	return &opening, tx.Commit()
}

func (h *handler) discardTicketOpening(ctx context.Context, guild, user string, opening *ticketOpening) error {
	_, err := h.Store.SQL().ExecContext(ctx, "DELETE FROM ticket_openings WHERE guild=? AND owner_id=? AND ticket_num=?", guild, user, opening.number)
	return err
}

func (h *handler) provisionTicketRoom(ctx context.Context, s *discordgo.Session, guild, user string, opening *ticketOpening, data discordgo.GuildChannelCreateData) (*discordgo.Channel, error) {
	data.Topic = fmt.Sprintf("Ticket #%04d · discord-bot:%s:%d", opening.number, user, opening.number)
	if opening.attempt != 0 {
		rooms, err := s.GuildChannels(guild, discordgo.WithContext(ctx))
		if err != nil {
			return nil, err
		}
		var found *discordgo.Channel
		for _, room := range rooms {
			if room != nil && room.Topic == data.Topic && ticketTextChannel(room, room.ID, guild) {
				if found != nil {
					return nil, errors.New("multiple rooms match ticket opening")
				}
				found = room
			}
		}
		if found != nil {
			return found, nil
		}
		// Discord may have accepted a request that timed out locally. Give such
		// requests time to settle before treating an absent room as a failed attempt.
		if time.Now().Unix()-opening.attempt < 60 {
			return nil, errors.New("previous ticket opening is still settling")
		}
	}
	attempt := time.Now().Unix()
	res, err := h.Store.SQL().ExecContext(ctx, `UPDATE ticket_openings SET attempted_at=?
		WHERE guild=? AND owner_id=? AND ticket_num=? AND attempted_at=?`, attempt, guild, user, opening.number, opening.attempt)
	if err != nil {
		return nil, err
	}
	updated, err := res.RowsAffected()
	if err != nil || updated != 1 {
		return nil, errors.New("ticket opening changed")
	}
	room, err := s.GuildChannelCreateComplex(guild, data, discordgo.WithContext(ctx), discordgo.WithRestRetries(0))
	if err != nil {
		var rest *discordgo.RESTError
		if errors.As(err, &rest) && rest.Response != nil && rest.Response.StatusCode >= 400 && rest.Response.StatusCode < 500 && rest.Response.StatusCode != 408 {
			_, _ = h.Store.SQL().ExecContext(ctx, "UPDATE ticket_openings SET attempted_at=0 WHERE guild=? AND owner_id=? AND ticket_num=? AND attempted_at=?", guild, user, opening.number, attempt)
		}
		return nil, err
	}
	if room == nil || room.ID == "" || !ticketTextChannel(room, room.ID, guild) {
		return nil, errors.New("invalid ticket channel receipt")
	}
	return room, nil
}

func (h *handler) ticketWelcomeFound(ctx context.Context, s *discordgo.Session, channel string) (bool, error) {
	if h.BotID == "" {
		return false, errors.New("unknown bot identity")
	}
	messages, err := s.ChannelMessages(channel, 100, "", "", "", discordgo.WithContext(ctx))
	if err != nil {
		return false, err
	}
	for _, msg := range messages {
		if msg == nil || msg.Author == nil || msg.Author.ID != h.BotID {
			continue
		}
		for _, component := range msg.Components {
			row, ok := component.(*discordgo.ActionsRow)
			if !ok {
				continue
			}
			for _, item := range row.Components {
				if button, ok := item.(*discordgo.Button); ok && button.CustomID == "ticket_close" {
					return true, nil
				}
			}
		}
	}
	return false, nil
}
