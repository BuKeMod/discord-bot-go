package featureutil

import (
	"context"
	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
)

func Button(id, label string) discordgo.Button {
	return discordgo.Button{CustomID: id, Label: label, Style: discordgo.SecondaryButton}
}
func Row(items ...discordgo.MessageComponent) discordgo.ActionsRow {
	return discordgo.ActionsRow{Components: items}
}
func ChannelLabel(id string) string {
	if id == "" {
		return "ยังไม่ได้เลือก"
	}
	return "<#" + id + ">"
}

// Navigate re-renders an allowlisted read-only command in the private message.
// Callers choose the command, never forwarding an arbitrary component ID.
func Navigate(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, name string, page int) error {
	r := feature.CurrentRegistry(ctx)
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}); err != nil {
		return err
	}
	data := discordgo.ApplicationCommandInteractionData{Name: name}
	if page > 0 {
		data.Options = []*discordgo.ApplicationCommandInteractionDataOption{{Name: "page", Type: discordgo.ApplicationCommandOptionInteger, Value: float64(page)}}
	}
	command := *i.Interaction
	command.Type = discordgo.InteractionApplicationCommand
	command.Data = data
	ctx, out := feature.ContextWithResponse(ctx)
	msg, err := r.Execute(ctx, s, &discordgo.InteractionCreate{Interaction: &command})
	if err != nil {
		msg = "เปิดหน้านี้ไม่ได้ กรุณาลองอีกครั้ง"
		out.Embed = nil
		out.Components = nil
	}
	if out.Embed == nil {
		out.Embed = &discordgo.MessageEmbed{Description: msg, Color: 0x5865F2}
	}
	if name == "repair" {
		out.Components = append(out.Components, Row(Button("setup_home", "กลับหน้าหลัก")))
	}
	empty := ""
	_, err = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &empty, Embeds: &[]*discordgo.MessageEmbed{out.Embed}, Components: &out.Components, AllowedMentions: &discordgo.MessageAllowedMentions{}})
	return err
}

// Menu updates only private views. When opened from a shared message, start a private response.
func Menu(s *discordgo.Session, i *discordgo.InteractionCreate, title, description string, rows ...discordgo.MessageComponent) error {
	typ := discordgo.InteractionResponseChannelMessageWithSource
	flags := discordgo.MessageFlagsEphemeral
	if i.Message != nil && i.Message.Flags&discordgo.MessageFlagsEphemeral != 0 {
		typ = discordgo.InteractionResponseUpdateMessage
		flags = 0
	}
	if rows == nil {
		rows = []discordgo.MessageComponent{}
	}
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: typ, Data: &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{{Title: title, Description: description, Color: 0x5865F2}}, Components: rows, Flags: flags, AllowedMentions: &discordgo.MessageAllowedMentions{}}})
}

func InvalidInput(ctx context.Context, reason, example string) (string, error) {
	message := reason + "\nตัวอย่าง  `" + example + "`"
	feature.SetEmbed(ctx, &discordgo.MessageEmbed{Title: "ข้อมูลไม่ถูกต้อง", Description: message, Color: 0xFEE75C})
	return message, nil
}
