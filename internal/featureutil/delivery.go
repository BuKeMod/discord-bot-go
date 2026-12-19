package featureutil

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/bwmarrin/discordgo"
)

// SendMessageWithNonce enables Discord's short-lived deduplication for retryable sends.
func SendMessageWithNonce(ctx context.Context, s *discordgo.Session, channel, nonce string, message *discordgo.MessageSend) (*discordgo.Message, error) {
	payload := struct {
		*discordgo.MessageSend
		Nonce        string `json:"nonce"`
		EnforceNonce bool   `json:"enforce_nonce"`
	}{message, nonce, true}
	endpoint := discordgo.EndpointChannelMessages(channel)
	var body []byte
	var err error
	if len(message.Files) == 0 {
		body, err = s.RequestWithBucketID(http.MethodPost, endpoint, payload, endpoint, discordgo.WithContext(ctx), discordgo.WithRestRetries(0))
	} else {
		var contentType string
		contentType, body, err = discordgo.MultipartBodyWithJSON(payload, message.Files)
		if err == nil {
			body, err = s.RequestRaw(http.MethodPost, endpoint, contentType, body, endpoint, 0, discordgo.WithContext(ctx), discordgo.WithRestRetries(0))
		}
	}
	if err != nil {
		return nil, err
	}
	var receipt discordgo.Message
	if err := json.Unmarshal(body, &receipt); err != nil || receipt.ID == "" {
		return nil, errors.New("missing Discord delivery receipt")
	}
	return &receipt, nil
}
