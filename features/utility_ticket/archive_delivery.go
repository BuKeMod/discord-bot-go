package utility_ticket

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/storage"
)

func (h *handler) sendArchivePart(ctx context.Context, s *discordgo.Session, ticket *storage.TicketInfo, target, revision string, dm bool, parts [][]byte, part int) error {
	if dm {
		allowed, err := h.Store.ArchivePolicyAllowed(ctx, ticket.Guild, "dm")
		if err != nil || !allowed {
			return errors.New("DM archive restricted by owner")
		}
	}
	key := archiveDeliveryKey(ticket.ChannelID, target, revision, part)
	content := fmt.Sprintf("ประวัติ Ticket #%04d (%d/%d) · `%s`", ticket.TicketNum, part+1, len(parts), key)
	filename := fmt.Sprintf("ticket-%04d-%03d.html", ticket.TicketNum, part+1)
	db := h.Store.SQL()
	var messageID string
	var started int64
	err := db.QueryRowContext(ctx, `SELECT started_at,message_id FROM ticket_archive_deliveries
		WHERE channel_id=? AND delivery_key=?`, ticket.ChannelID, key).Scan(&started, &messageID)
	if err == nil {
		if messageID != "" {
			return nil
		}
		if !dm {
			channel, err := s.Channel(target, discordgo.WithContext(ctx))
			if err != nil || !ticketTextChannel(channel, target, ticket.Guild) {
				return errors.New("verify archive log history")
			}
			allowed, err := featureutil.BotHasChannelPermissions(ctx, s, ticket.Guild, h.BotID, channel, discordgo.PermissionViewChannel|discordgo.PermissionReadMessageHistory)
			if err != nil || !allowed {
				return errors.New("verify archive log history")
			}
		}
		messageID, err = h.findDeliveredPart(ctx, s, target, content, filename, started)
		if err != nil {
			return err
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		if _, err := db.ExecContext(ctx, `INSERT INTO ticket_archive_deliveries(channel_id,delivery_key,started_at) VALUES(?,?,?)`, ticket.ChannelID, key, time.Now().Unix()); err != nil {
			return errors.New("record archive delivery")
		}
	} else {
		return errors.New("read archive delivery")
	}
	if messageID == "" {
		if dm && archiveSource(ctx, s, ticket) == nil {
			return errors.New("archive source changed")
		}
		if !dm && !h.archiveChannelAllowed(ctx, s, ticket, target) {
			return errors.New("archive audience changed")
		}
		msg, err := featureutil.SendMessageWithNonce(ctx, s, target, key, &discordgo.MessageSend{Content: content, Files: []*discordgo.File{{Name: filename, Reader: bytes.NewReader(parts[part])}}})
		if err != nil {
			var rest *discordgo.RESTError
			if errors.As(err, &rest) && rest.Response != nil && rest.Response.StatusCode >= 400 && rest.Response.StatusCode < 500 && rest.Response.StatusCode != 408 {
				_, _ = db.ExecContext(ctx, "DELETE FROM ticket_archive_deliveries WHERE channel_id=? AND delivery_key=? AND message_id=''", ticket.ChannelID, key)
			}
			return errors.New("send transcript")
		}
		messageID = msg.ID
	}
	if _, err := db.ExecContext(ctx, `UPDATE ticket_archive_deliveries SET message_id=? WHERE channel_id=? AND delivery_key=?`, messageID, ticket.ChannelID, key); err != nil {
		return errors.New("save archive delivery receipt")
	}
	return nil
}

func archiveDeliveryKey(ticket, target, revision string, part int) string {
	hash := sha256.Sum256(fmt.Appendf(nil, "%s:%s:%s:%d", ticket, target, revision, part))
	return fmt.Sprintf("%x", hash[:12])
}

// archivePartsReceipted checks the durable receipts represented by a checkpoint.
// The delivery key binds each receipt to this ticket, destination, revision, and part.
func (h *handler) archivePartsReceipted(ctx context.Context, ticket *storage.TicketInfo, target, revision string, parts [][]byte, sent int) (bool, error) {
	if ticket == nil || sent < 0 || sent > len(parts) {
		return false, nil
	}
	for part := 0; part < sent; part++ {
		var started int64
		var messageID string
		err := h.Store.SQL().QueryRowContext(ctx, `SELECT started_at,message_id FROM ticket_archive_deliveries WHERE channel_id=? AND delivery_key=?`, ticket.ChannelID, archiveDeliveryKey(ticket.ChannelID, target, revision, part)).Scan(&started, &messageID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (started <= 0 || messageID == "")) {
			return false, nil
		}
		if err != nil {
			return false, errors.New("read archive delivery receipts")
		}
	}
	return true, nil
}

func (h *handler) findDeliveredPart(ctx context.Context, s *discordgo.Session, target, content, filename string, started int64) (string, error) {
	if h.BotID == "" {
		return "", errors.New("archive delivery identity unknown")
	}
	before := ""
	for page := 0; page < 10; page++ {
		messages, err := s.ChannelMessages(target, 100, before, "", "", discordgo.WithContext(ctx))
		if err != nil {
			return "", errors.New("reconcile archive delivery")
		}
		for _, m := range messages {
			if m == nil || m.ID == "" || m.Author == nil || m.Author.ID != h.BotID || m.Content != content {
				continue
			}
			if m.Timestamp.IsZero() {
				return "", errors.New("archive delivery timestamp unknown")
			}
			if m.Timestamp.Unix() < started-5 {
				continue
			}
			for _, file := range m.Attachments {
				if file != nil && file.Filename == filename {
					return m.ID, nil
				}
			}
		}
		if len(messages) < 100 {
			return "", nil
		}
		oldest := messages[len(messages)-1]
		if oldest == nil || oldest.ID == "" || oldest.ID == before {
			break
		}
		if !oldest.Timestamp.IsZero() && oldest.Timestamp.Unix() < started-5 {
			return "", nil
		}
		before = oldest.ID
	}
	return "", errors.New("archive delivery result unknown")
}
