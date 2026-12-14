package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/guildmodule"
	"personal-discord-bot/internal/storage"
)

func moduleDisplayName(key string) string {
	group, ok := guildmodule.Lookup(key)
	if !ok {
		return key
	}
	return group.Emoji + " " + group.Name
}

type Handler struct {
	Registry *feature.Registry
	Config   config.Config
	Store    *storage.Store
}

func (h *Handler) Handle(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if (!h.Config.MultiGuild && i.GuildID != h.Config.GuildID) || (h.Store != nil && !h.Store.GuildAllowed(i.GuildID)) {
		return
	}
	if i.Member == nil || i.Member.User == nil {
		return
	}
	if i.Type == discordgo.InteractionMessageComponent {
		customID := i.MessageComponentData().CustomID
		if mod := h.Registry.ComponentGroup(customID); mod != "" && h.Store != nil {
			enabled, err := h.Store.ModuleEnabled(context.Background(), i.GuildID, mod)
			if err != nil {
				slog.Warn("module status check failed", "operation", "component", "guild", i.GuildID)
				respondModuleCheckUnavailable(s, i)
				return
			}
			if !enabled {
				_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
					Type: discordgo.InteractionResponseChannelMessageWithSource,
					Data: &discordgo.InteractionResponseData{
						Content: fmt.Sprintf("⚠️ ฟังก์ชันนี้อยู่ในโมดูล **%s** ซึ่งถูกปิดใช้งานในเซิร์ฟเวอร์นี้โดยผู้ดูแลระบบ", moduleDisplayName(mod)),
						Flags:   discordgo.MessageFlagsEphemeral,
					},
				})
				return
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := h.Registry.ExecuteComponent(ctx, s, i); err != nil {
			slog.Error("component handler failed", "guild", i.GuildID, "interaction", i.ID, "error_type", fmt.Sprintf("%T", err))
		}
		return
	}
	if i.Type != discordgo.InteractionApplicationCommand {
		return
	}

	cmdName := i.ApplicationCommandData().Name
	if mod := h.Registry.CommandGroup(cmdName); mod != "" && h.Store != nil {
		enabled, err := h.Store.ModuleEnabled(context.Background(), i.GuildID, mod)
		if err != nil {
			slog.Warn("module status check failed", "operation", "command", "guild", i.GuildID)
			respondModuleCheckUnavailable(s, i)
			return
		}
		if !enabled {
			errMsg := fmt.Sprintf("⚠️ คำสั่ง `/%s` อยู่ในโมดูล **%s** ซึ่งถูกปิดใช้งานในเซิร์ฟเวอร์นี้โดยผู้ดูแลระบบ", cmdName, moduleDisplayName(mod))
			embed := BuildEmbed(cmdName, errMsg, true)
			_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{
					Embeds: []*discordgo.MessageEmbed{embed},
					Flags:  discordgo.MessageFlagsEphemeral,
				},
			})
			return
		}
	}

	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral}}); err != nil {
		slog.Warn("interaction acknowledgement failed")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	ctx, holder := feature.ContextWithResponse(ctx)
	content, err := h.execute(ctx, s, i)
	if err != nil {
		slog.Error("command failed", "command", cmdName, "guild", i.GuildID, "interaction", i.ID, "error_type", fmt.Sprintf("%T", err))
		content = commandFailure(cmdName, err, i.Member.Permissions&discordgo.PermissionAdministrator != 0)
		holder.Embeds, holder.Embed, holder.Components = nil, nil, nil
	}

	var embeds []*discordgo.MessageEmbed
	if holder.Embeds != nil && len(holder.Embeds) > 0 {
		embeds = holder.Embeds
	} else if holder.Embed != nil {
		embeds = []*discordgo.MessageEmbed{holder.Embed}
	} else {
		embeds = []*discordgo.MessageEmbed{BuildEmbed(cmdName, content, err != nil)}
	}

	edit := &discordgo.WebhookEdit{
		Embeds:          &embeds,
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	}
	if holder.Components != nil {
		edit.Components = &holder.Components
	}
	_, err = s.InteractionResponseEdit(i.Interaction, edit)
	if err != nil {
		slog.Warn("interaction response failed")
	}
}

func respondModuleCheckUnavailable(s *discordgo.Session, i *discordgo.InteractionCreate) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "⚠️ ตรวจสอบสถานะโมดูลไม่ได้ กรุณาลองอีกครั้ง",
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}
func (h *Handler) execute(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	return h.Registry.Execute(ctx, s, i)
}

func commandFailure(name string, err error, admin bool) string {
	reason := "ทำงานไม่สำเร็จ"
	fix := "ตรวจสถานะบอทและบันทึกเหตุการณ์ของเซิร์ฟเวอร์"
	var rest *discordgo.RESTError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		reason = "ใช้เวลานานเกินไป"
		fix = "ตรวจเครือข่ายและภาระงานของบอท"
	case errors.As(err, &rest) && rest.Response != nil && rest.Response.StatusCode == 403:
		reason = "ทำงานไม่ได้เพราะบอทไม่มีสิทธิ์"
		fix = "เปิด `/setup` แล้วตรวจสิทธิ์บอทในห้องและลำดับยศ"
	case errors.As(err, &rest) && rest.Response != nil && rest.Response.StatusCode == 404:
		reason = "ไม่พบรายการที่เลือก"
		fix = "ตรวจว่าห้องหรือสมาชิกที่เลือกยังอยู่ในเซิร์ฟเวอร์"
	}
	if !admin {
		fix = "หากยังพบปัญหาให้แจ้งผู้ดูแลพร้อมชื่อคำสั่งและเวลาที่ใช้"
	}
	return fmt.Sprintf("`/%s` %s ตรวจผลล่าสุดก่อนลองอีกครั้ง %s", name, reason, fix)
}
