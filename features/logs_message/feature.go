package logs_message

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
)

type cachedMessage struct {
	id           string
	channelID    string
	guildID      string
	authorID     string
	authorTag    string
	authorAvatar string
	content      string
	attachments  []string
	createdAt    time.Time
}

type messageCache struct {
	mu       sync.RWMutex
	capacity int
	entries  map[string]cachedMessage
	order    []string
}

func newCache(cap int) *messageCache {
	return &messageCache{
		capacity: cap,
		entries:  make(map[string]cachedMessage),
		order:    make([]string, 0, cap),
	}
}

func (c *messageCache) Set(m cachedMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.entries[m.id]; !exists {
		if len(c.order) >= c.capacity {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.entries, oldest)
		}
		c.order = append(c.order, m.id)
	}
	c.entries[m.id] = m
}

func (c *messageCache) Get(id string) (cachedMessage, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	m, ok := c.entries[id]
	return m, ok
}

func (c *messageCache) Delete(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, id)
}

type module struct {
	feature.Dependencies
	cache *messageCache
}

func New(d feature.Dependencies) feature.Module {
	if !d.Config.MessageLogsEnabled && !d.Config.TicketTranscriptsEnabled {
		return feature.Module{Name: "Logs_message", Group: "logs"}
	}
	m := &module{
		Dependencies: d,
		cache:        newCache(1000),
	}

	return feature.Module{
		Name: "Logs_message", Group: "logs",
		Intents:       discordgo.IntentsGuildMessages | discordgo.IntentsMessageContent,
		MessageCreate: m.onMessageCreate,
		MessageUpdate: m.onMessageUpdate,
		MessageDelete: m.onMessageDelete,
	}
}

func (m *module) onMessageCreate(s *discordgo.Session, e *discordgo.MessageCreate) {
	if e == nil || e.Message == nil || e.Author == nil || e.Author.Bot {
		return
	}
	if m.Store == nil || e.GuildID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !m.Store.IsModuleEnabled(ctx, e.GuildID, "logs") || !m.Store.IsModuleEnabled(ctx, e.GuildID, "message_logs") {
		return
	}
	if !publicSourceInState(s, e.GuildID, e.ChannelID) || !m.isNonTicket(ctx, e.ChannelID) {
		return
	}

	var attachNames []string
	for _, a := range e.Attachments {
		if a != nil && a.Filename != "" {
			attachNames = append(attachNames, a.Filename)
		}
	}

	authorTag := e.Author.Username
	if e.Author.Discriminator != "" && e.Author.Discriminator != "0" {
		authorTag += "#" + e.Author.Discriminator
	}

	m.cache.Set(cachedMessage{
		id:           e.ID,
		channelID:    e.ChannelID,
		guildID:      e.GuildID,
		authorID:     e.Author.ID,
		authorTag:    authorTag,
		authorAvatar: e.Author.AvatarURL("128"),
		content:      e.Content,
		attachments:  attachNames,
		createdAt:    time.Now(),
	})
}

func (m *module) onMessageUpdate(s *discordgo.Session, e *discordgo.MessageUpdate) {
	if e == nil || e.Message == nil || m.Store == nil {
		return
	}
	if e.Author != nil && e.Author.Bot {
		return
	}

	cached, found := m.cache.Get(e.ID)
	if !found || cached.guildID != e.GuildID || cached.channelID != e.ChannelID {
		return
	}

	// Only log if content actually changed
	if e.Content == "" || e.Content == cached.content {
		return
	}

	guildID := e.GuildID
	if guildID == "" {
		guildID = cached.guildID
	}
	if guildID == "" {
		guildID = m.Config.GuildID
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if !m.Store.IsModuleEnabled(ctx, guildID, "logs") || !m.Store.IsModuleEnabled(ctx, guildID, "message_logs") {
		return
	}

	logChannelID, err := m.Store.LogChannel(ctx, guildID, "message")
	if err != nil || logChannelID == "" {
		return
	}
	if !publicSourceInState(s, guildID, cached.channelID) || !m.canSendMessageLog(ctx, s, guildID, cached.channelID, logChannelID) {
		m.cache.Delete(e.ID)
		return
	}

	oldContent := truncate(cached.content, 1000)
	newContent := truncate(e.Content, 1000)
	if oldContent == "" {
		oldContent = "*(ไม่มีเนื้อหา)*"
	}
	if newContent == "" {
		newContent = "*(ไม่มีเนื้อหา)*"
	}

	now := time.Now()
	jumpURL := fmt.Sprintf("https://discord.com/channels/%s/%s/%s", guildID, cached.channelID, e.ID)

	embed := &discordgo.MessageEmbed{
		Title: "✏️ ข้อความถูกแก้ไข",
		Color: 0x3498DB, // Blue
		Author: &discordgo.MessageEmbedAuthor{
			Name:    cached.authorTag,
			IconURL: cached.authorAvatar,
		},
		Fields: []*discordgo.MessageEmbedField{
			{Name: "ผู้ส่ง", Value: fmt.Sprintf("<@%s> (`%s`)", cached.authorID, cached.authorID), Inline: true},
			{Name: "ห้อง", Value: fmt.Sprintf("<#%s>", cached.channelID), Inline: true},
			{Name: "ลิงก์ข้อความ", Value: fmt.Sprintf("[กระโดดไปยังข้อความ](%s)", jumpURL), Inline: false},
			{Name: "ก่อนแก้ไข", Value: oldContent, Inline: false},
			{Name: "หลังแก้ไข", Value: newContent, Inline: false},
		},
		Timestamp: now.Format(time.RFC3339),
	}

	_, _ = s.ChannelMessageSendEmbed(logChannelID, embed, discordgo.WithContext(ctx))

	// Update cached message with new content
	cached.content = e.Content
	m.cache.Set(cached)
}

func (m *module) onMessageDelete(s *discordgo.Session, e *discordgo.MessageDelete) {
	if e == nil || e.Message == nil || m.Store == nil {
		return
	}

	guildID := e.GuildID
	if guildID == "" {
		guildID = m.Config.GuildID
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if !m.Store.IsModuleEnabled(ctx, guildID, "logs") || !m.Store.IsModuleEnabled(ctx, guildID, "message_logs") {
		return
	}

	logChannelID, err := m.Store.LogChannel(ctx, guildID, "message")
	if err != nil || logChannelID == "" {
		return
	}

	cached, found := m.cache.Get(e.ID)
	if found && (cached.guildID != guildID || cached.channelID != e.ChannelID) {
		return
	}
	if found {
		m.cache.Delete(e.ID)
	}
	if !m.canSendMessageLog(ctx, s, guildID, e.ChannelID, logChannelID) {
		return
	}
	now := time.Now()

	var embed *discordgo.MessageEmbed

	if found {
		// Discord can merge delete audit entries and does not supply the deleted message ID.
		fields := []*discordgo.MessageEmbedField{
			{Name: "ผู้ส่ง", Value: fmt.Sprintf("<@%s> (`%s`)", cached.authorID, cached.authorID), Inline: true},
			{Name: "ห้อง", Value: fmt.Sprintf("<#%s>", cached.channelID), Inline: true},
			{Name: "ผู้ลบ", Value: "ไม่ทราบ", Inline: true},
		}

		content := truncate(cached.content, 1000)
		if content == "" {
			content = "*(ไม่มีเนื้อหาข้อความ)*"
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "ข้อความที่ถูกลบ",
			Value:  content,
			Inline: false,
		})

		if len(cached.attachments) > 0 {
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:   "ไฟล์แนบ",
				Value:  strings.Join(cached.attachments, ", "),
				Inline: false,
			})
		}

		embed = &discordgo.MessageEmbed{
			Title: "🗑️ ข้อความถูกลบ",
			Color: 0xED4245, // Red
			Author: &discordgo.MessageEmbedAuthor{
				Name:    cached.authorTag,
				IconURL: cached.authorAvatar,
			},
			Fields:    fields,
			Timestamp: now.Format(time.RFC3339),
		}
	} else {
		// Not found in cache
		embed = &discordgo.MessageEmbed{
			Title: "🗑️ ข้อความถูกลบ (ไม่อยู่ในแคช)",
			Color: 0xED4245, // Red
			Fields: []*discordgo.MessageEmbedField{
				{Name: "รหัสข้อความ (ID)", Value: e.ID, Inline: true},
				{Name: "ห้อง", Value: fmt.Sprintf("<#%s>", e.ChannelID), Inline: true},
				{Name: "รายละเอียด", Value: "*(ข้อความนี้ถูกส่งก่อนบอทเริ่มทำงาน หรือเกินขีดจำกัดแคช)*", Inline: false},
			},
			Timestamp: now.Format(time.RFC3339),
		}
	}

	if embed != nil {
		_, _ = s.ChannelMessageSendEmbed(logChannelID, embed, discordgo.WithContext(ctx))
	}
}

func truncate(text string, max int) string {
	runes := []rune(text)
	if len(runes) > max {
		return string(runes[:max]) + "... (ถูกตัดทอน)"
	}
	return text
}
