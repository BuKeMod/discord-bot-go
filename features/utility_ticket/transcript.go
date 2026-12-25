package utility_ticket

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// Discord limits message attachments by size. Keep transcript files below the
// commonly available upload limit and split only between complete messages.
const transcriptPartMaxBytes = 8 * 1024 * 1024
const transcriptPageSize = 100
const transcriptMaxMessages = 5000
const transcriptMaxHistoryBytes = 16 * 1024 * 1024
const transcriptMaxOutputBytes = 24 * 1024 * 1024

var errTranscriptLimit = errors.New("transcript exceeds archive limits")

func readTranscript(ctx context.Context, s *discordgo.Session, channelID string) ([]*discordgo.Message, string, error) {
	if s == nil {
		return nil, "", fmt.Errorf("transcript: nil Discord session")
	}
	return collectMessages(ctx, func(limit int, before string) ([]*discordgo.Message, error) {
		return s.ChannelMessages(channelID, limit, before, "", "", discordgo.WithContext(ctx))
	})
}

type transcriptFetch func(limit int, before string) ([]*discordgo.Message, error)

func collectMessages(ctx context.Context, fetch transcriptFetch) ([]*discordgo.Message, string, error) {
	if fetch == nil {
		return nil, "", fmt.Errorf("transcript: nil message fetcher")
	}
	var messages []*discordgo.Message // fetched newest first; renderer preserves this contract
	newestID := ""
	before := ""
	retainedBytes := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, "", fmt.Errorf("transcript fetch: %w", err)
		}
		page, err := fetch(transcriptPageSize, before)
		if err != nil {
			return nil, "", fmt.Errorf("transcript fetch: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return nil, "", fmt.Errorf("transcript fetch: %w", err)
		}
		if len(page) == 0 {
			break
		}
		if len(page) > transcriptPageSize || len(page)+len(messages) > transcriptMaxMessages {
			return nil, "", errTranscriptLimit
		}
		for _, msg := range page {
			if msg == nil || msg.ID == "" {
				return nil, "", fmt.Errorf("invalid message in transcript")
			}
			entry := &discordgo.Message{ID: msg.ID, Timestamp: msg.Timestamp, Content: msg.Content}
			retainedBytes += len(msg.ID) + len(msg.Content)
			if author := msg.Author; author != nil {
				entry.Author = &discordgo.User{ID: author.ID, Username: author.Username, Discriminator: author.Discriminator, Avatar: author.Avatar}
				retainedBytes += len(author.ID) + len(author.Username) + len(author.Discriminator) + len(author.Avatar)
			}
			for _, file := range msg.Attachments {
				if file != nil {
					retainedBytes += len(file.ID) + len(file.Filename) + len(file.URL) + 64
					if retainedBytes > transcriptMaxHistoryBytes {
						return nil, "", errTranscriptLimit
					}
					entry.Attachments = append(entry.Attachments, &discordgo.MessageAttachment{ID: file.ID, Filename: file.Filename, URL: file.URL})
				}
			}
			if retainedBytes > transcriptMaxHistoryBytes {
				return nil, "", errTranscriptLimit
			}
			messages = append(messages, entry)
		}
		if newestID == "" {
			newestID = page[0].ID
		}
		if len(page) < transcriptPageSize {
			break
		}
		last := page[len(page)-1]
		if last == nil || last.ID == "" || last.ID == before {
			return nil, "", fmt.Errorf("transcript fetch: invalid pagination cursor")
		}
		before = last.ID
	}
	return messages, newestID, nil
}

// Only hash persistent fields. Discord refreshes signed URLs and author profiles
// independently of message edits. The prefix excludes legacy HTML checkpoints.
func transcriptDigest(messages []*discordgo.Message) string {
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, m := range messages {
		author := ""
		if m.Author != nil {
			author = m.Author.ID
		}
		_ = enc.Encode([]string{"message", m.ID, author, m.Content})
		for _, a := range m.Attachments {
			if a == nil {
				continue
			}
			path, _, _ := strings.Cut(a.URL, "?")
			_ = enc.Encode([]string{"attachment", a.ID, a.Filename, path})
		}
	}
	return fmt.Sprintf("v2:%x", h.Sum(nil))
}

func splitTranscriptMessages(guildID, channelID string, ticketNum int, ownerID, closerID, reason string, messages []*discordgo.Message) ([][]byte, error) {
	var buf bytes.Buffer

	buf.WriteString(`<!DOCTYPE html>
<html lang="th"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>Ticket #` + fmt.Sprintf("%04d", ticketNum) + ` Transcript</title>
<style>body{margin:0;padding:20px;background:#313338;color:#dbdee1;font-family:'Segoe UI',Tahoma,sans-serif}.header{background:#2b2d31;border-radius:8px;padding:20px;margin-bottom:20px;border-left:4px solid #5865f2}.header h1{margin:0 0 10px;color:#fff;font-size:24px}.header p{margin:4px 0;font-size:14px;color:#949ba4}.message-list{display:flex;flex-direction:column;gap:12px}.message{display:flex;gap:16px;padding:8px 12px;border-radius:6px}.avatar{width:42px;height:42px;border-radius:50%;background:#5865f2;flex-shrink:0}.msg-body{flex-grow:1}.msg-header{margin-bottom:4px}.username{font-weight:600;color:#fff;font-size:15px;margin-right:8px}.timestamp{font-size:12px;color:#949ba4}.content{font-size:14px;line-height:1.4;word-break:break-word}.attachment{margin-top:6px;font-size:13px}.attachment a{color:#00a8fc;text-decoration:none}</style></head><body>
<div class="header"><h1>🎫 Ticket #` + fmt.Sprintf("%04d", ticketNum) + ` Transcript</h1>
<p><strong>ผู้เปิด Ticket:</strong> User ID: ` + html.EscapeString(ownerID) + `</p><p><strong>ผู้ปิด Ticket:</strong> User ID: ` + html.EscapeString(closerID) + `</p>
<p><strong>เหตุผล:</strong> ` + html.EscapeString(reason) + `</p><p><strong>จำนวนข้อความ:</strong> ` + fmt.Sprintf("%d", len(messages)) + ` ข้อความ</p>
<p>Guild: ` + html.EscapeString(guildID) + ` · Channel: ` + html.EscapeString(channelID) + `</p></div><div class="message-list">`)
	header := buf.String()
	const footer = "</div></body></html>"
	var parts [][]byte
	completedBytes := 0
	for i := len(messages) - 1; i >= 0; i-- {
		row := renderMessage(messages[i])
		if len(header)+len(row)+len(footer) > transcriptPartMaxBytes {
			return nil, fmt.Errorf("message too large for transcript")
		}
		if buf.Len()+len(row)+len(footer) > transcriptPartMaxBytes {
			buf.WriteString(footer)
			completedBytes += buf.Len()
			parts = append(parts, buf.Bytes())
			buf = bytes.Buffer{}
			buf.WriteString(header)
		}
		if completedBytes+buf.Len()+len(row)+len(footer) > transcriptMaxOutputBytes {
			return nil, errTranscriptLimit
		}
		buf.WriteString(row)
	}
	buf.WriteString(footer)
	return append(parts, buf.Bytes()), nil
}

func renderMessage(msg *discordgo.Message) string {
	var buf bytes.Buffer
	name, avatar := "Unknown", ""
	if msg.Author != nil {
		name = msg.Author.Username
		if msg.Author.Discriminator != "" && msg.Author.Discriminator != "0" {
			name += "#" + msg.Author.Discriminator
		}
		avatar = msg.Author.AvatarURL("64")
	}
	buf.WriteString(`<div class="message">`)
	if avatar != "" {
		buf.WriteString(`<img class="avatar" src="` + html.EscapeString(avatar) + `" alt="Avatar">`)
	} else {
		buf.WriteString(`<div class="avatar"></div>`)
	}
	buf.WriteString(`<div class="msg-body"><div class="msg-header"><span class="username">` + html.EscapeString(name) + `</span><span class="timestamp">` + html.EscapeString(msg.Timestamp.Format("02/01/2006 15:04:05")) + `</span></div><div class="content">` + strings.ReplaceAll(html.EscapeString(msg.Content), "\n", "<br>") + `</div>`)
	for _, att := range msg.Attachments {
		if att != nil {
			buf.WriteString(`<div class="attachment">📎 ไฟล์แนบ: `)
			name := html.EscapeString(att.Filename)
			if trustedAttachmentURL(att.URL) {
				buf.WriteString(`<a href="` + html.EscapeString(att.URL) + `" target="_blank" rel="noopener noreferrer">` + name + `</a>`)
			} else {
				buf.WriteString(name)
			}
			buf.WriteString(`</div>`)
		}
	}
	buf.WriteString(`</div></div>`)
	return buf.String()
}

func trustedAttachmentURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || !strings.HasPrefix(parsed.EscapedPath(), "/attachments/") {
		return false
	}
	switch strings.ToLower(parsed.Host) {
	case "cdn.discordapp.com", "media.discordapp.net":
		return true
	default:
		return false
	}
}
