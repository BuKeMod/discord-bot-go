package utility_ticket

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func transcriptMessages(n int) []*discordgo.Message {
	msgs := make([]*discordgo.Message, n)
	for i := range msgs {
		msgs[i] = &discordgo.Message{ID: fmt.Sprintf("%03d", n-i), Content: fmt.Sprintf("message-%03d", n-i)}
	}
	return msgs
}

func TestCollectTranscriptPartsPagination(t *testing.T) {
	for _, count := range []int{0, 100, 101} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			all := transcriptMessages(count)
			calls := 0
			fetch := func(limit int, before string) ([]*discordgo.Message, error) {
				calls++
				if limit != transcriptPageSize {
					t.Fatalf("limit = %d", limit)
				}
				start := 0
				if before != "" {
					for start < len(all) && all[start].ID != before {
						start++
					}
					if start == len(all) {
						t.Fatalf("unknown cursor %q", before)
					}
					start++
				}
				end := start + limit
				if end > len(all) {
					end = len(all)
				}
				return all[start:end], nil
			}
			messages, newest, err := collectMessages(context.Background(), fetch)
			if err != nil {
				t.Fatal(err)
			}
			parts, err := splitTranscriptMessages("g", "c", 7, "o", "x", "reason", messages)
			if err != nil {
				t.Fatal(err)
			}
			if count > 0 && newest != all[0].ID {
				t.Fatalf("newest ID = %q", newest)
			}
			wantCalls := 1
			if count >= 100 {
				wantCalls = 2
			}
			if calls != wantCalls {
				t.Fatalf("fetch calls = %d, want %d", calls, wantCalls)
			}
			if count == 0 {
				if len(parts) != 1 {
					t.Fatalf("zero messages: got %d files", len(parts))
				}
				return
			}
			joined := strings.Join([]string{string(parts[0])}, "")
			if len(parts) > 1 {
				for _, p := range parts[1:] {
					joined += string(p)
				}
			}
			if strings.Count(joined, "class=\"message\"") != count {
				t.Fatalf("rendered %d messages, want %d", strings.Count(joined, "class=\"message\""), count)
			}
			if strings.Index(joined, "message-001") > strings.Index(joined, fmt.Sprintf("message-%03d", count)) {
				t.Fatal("renderer did not preserve chronological order")
			}
		})
	}
}

func TestCollectTranscriptPartsFailsClosed(t *testing.T) {
	wantErr := errors.New("fetch failed")
	parts, newest, err := collectMessages(context.Background(), func(int, string) ([]*discordgo.Message, error) { return nil, wantErr })
	if err == nil || !errors.Is(err, wantErr) || parts != nil || newest != "" {
		t.Fatalf("got parts=%v newest=%q err=%v", parts, newest, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	parts, newest, err = collectMessages(ctx, func(int, string) ([]*discordgo.Message, error) {
		t.Fatal("fetch called after cancellation")
		return nil, nil
	})
	if err == nil || parts != nil || newest != "" {
		t.Fatalf("cancelled fetch returned parts=%v newest=%q err=%v", parts, newest, err)
	}
}

func TestSplitTranscriptMessagesKeepsFilesBoundedAndComplete(t *testing.T) {
	msgs := []*discordgo.Message{{ID: "2", Content: strings.Repeat("a", 5*1024*1024)}, {ID: "1", Content: strings.Repeat("b", 5*1024*1024)}}
	parts, err := splitTranscriptMessages("g", "c", 1, "o", "x", "r", msgs)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 {
		t.Fatalf("got %d parts, want 2", len(parts))
	}
	for _, part := range parts {
		if len(part) > transcriptPartMaxBytes {
			t.Fatalf("part is %d bytes", len(part))
		}
	}
	if !strings.Contains(string(parts[0]), strings.Repeat("b", 32)) || !strings.Contains(string(parts[1]), strings.Repeat("a", 32)) {
		t.Fatal("split lost or reordered message content")
	}
}

func TestDigestUsesStableFields(t *testing.T) {
	a := &discordgo.MessageAttachment{ID: "file", Filename: "a.txt", URL: "https://cdn/path?sig=1"}
	m := &discordgo.Message{ID: "1", Content: "hello", Author: &discordgo.User{ID: "u", Username: "name"}, Attachments: []*discordgo.MessageAttachment{a}}
	digest := func() string { return transcriptDigest([]*discordgo.Message{m}) }
	before := digest()
	a.URL = "https://cdn/path?sig=2"
	m.Author.Username = "updated"
	m.Author.Avatar = "new"
	if digest() != before {
		t.Fatal("profile and signature refresh changed digest")
	}
	for _, field := range []*string{&a.ID, &a.Filename, &m.ID, &m.Author.ID, &m.Content} {
		*field += "x"
		if digest() == before {
			t.Fatal("changed content not detected")
		}
		*field = strings.TrimSuffix(*field, "x")
	}
}

func TestTranscriptRejectsOversizedHistoryWithoutTruncation(t *testing.T) {
	pages := 0
	messages, latest, err := collectMessages(t.Context(), func(limit int, _ string) ([]*discordgo.Message, error) {
		page := transcriptMessages(limit)
		pages++
		page[len(page)-1].ID = fmt.Sprint(pages, "-cursor")
		return page, nil
	})
	if !errors.Is(err, errTranscriptLimit) || messages != nil || latest != "" || pages != transcriptMaxMessages/transcriptPageSize+1 {
		t.Fatalf("history should be rejected after a bounded number of calls: %d, %q, %v", pages, latest, err)
	}
}

func TestTranscriptAttachmentOnlyLinksTrustedHTTPSCDN(t *testing.T) {
	for _, tc := range []struct {
		url    string
		linked bool
	}{
		{"https://cdn.discordapp.com/attachments/1/2/a.txt?x=1&y=2", true},
		{"https://media.discordapp.net/attachments/1/2/a.txt", true},
		{"https://cdn.discordapp.com.example.test/attachments/1/2/a.txt", false},
		{"https://user@cdn.discordapp.com/attachments/1/2/a.txt", false},
		{"http://cdn.discordapp.com/attachments/1/2/a.txt", false},
		{"javascript:inert", false},
	} {
		row := renderMessage(&discordgo.Message{Content: "<body>", Attachments: []*discordgo.MessageAttachment{{Filename: "<&>.txt", URL: tc.url}}})
		if strings.Contains(row, `<a href=`) != tc.linked || !strings.Contains(row, "&lt;&amp;&gt;.txt") || strings.Contains(row, "<body>") {
			t.Fatalf("unexpected markup for %q: %s", tc.url, row)
		}
		if tc.linked && !strings.Contains(row, `rel="noopener noreferrer"`) {
			t.Fatal("missing link isolation")
		}
	}
}
