// Package guildsettings contains guild configuration operations shared by user interfaces.
// Callers must authorize the user before invoking these operations.
package guildsettings

import (
	"context"
	"errors"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/featureutil"
	"personal-discord-bot/internal/storage"
)

const DefaultWelcomeMessage = "ยินดีต้อนรับ {user} เข้าสู่ {server}!"

var (
	ErrWelcomeChannel     = errors.New("invalid welcome channel")
	ErrWelcomePermissions = errors.New("bot lacks welcome channel permissions")
)

// SetWelcome validates the channel against Discord before saving. An empty
// message selects the default; callers wishing to keep an existing message
// should supply it explicitly. Authorization is the caller's responsibility.
func SetWelcome(ctx context.Context, store *storage.Store, session *discordgo.Session, botID, guildID, channelID, message string) error {
	w, err := validateWelcome(ctx, store, session, botID, guildID, channelID, message)
	if err != nil {
		return err
	}
	return store.SetWelcome(ctx, guildID, w)
}

// SetWelcomeIfUnchanged is used by forms that may be open concurrently.
func SetWelcomeIfUnchanged(ctx context.Context, store *storage.Store, session *discordgo.Session, botID, guildID, channelID, message string, old storage.Welcome) (bool, error) {
	w, err := validateWelcome(ctx, store, session, botID, guildID, channelID, message)
	if err != nil {
		return false, err
	}
	return store.CompareAndSetWelcome(ctx, guildID, old, w)
}

func validateWelcome(ctx context.Context, store *storage.Store, session *discordgo.Session, botID, guildID, channelID, message string) (storage.Welcome, error) {
	if store == nil || session == nil || guildID == "" || channelID == "" || !store.GuildAllowed(guildID) {
		return storage.Welcome{}, ErrWelcomeChannel
	}
	channel, err := session.Channel(channelID, discordgo.WithContext(ctx))
	if err != nil {
		return storage.Welcome{}, err
	}
	if channel == nil || channel.ID != channelID || channel.GuildID != guildID || channel.Type != discordgo.ChannelTypeGuildText {
		return storage.Welcome{}, ErrWelcomeChannel
	}
	ok, err := featureutil.BotHasChannelPermissions(ctx, session, guildID, botID, channel, discordgo.PermissionViewChannel|discordgo.PermissionSendMessages)
	if err != nil {
		return storage.Welcome{}, err
	}
	if !ok {
		return storage.Welcome{}, ErrWelcomePermissions
	}
	if message == "" {
		message = DefaultWelcomeMessage
	}
	return storage.Welcome{Channel: channelID, Message: message}, nil
}
