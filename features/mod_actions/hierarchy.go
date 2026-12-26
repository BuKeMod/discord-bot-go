package mod_actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/bwmarrin/discordgo"
)

func moderationDenial(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, targetID string) (string, error) {
	const hierarchyDenied = "คุณดำเนินการกับสมาชิกที่มียศเท่ากับหรือสูงกว่าคุณ หรือเจ้าของเซิร์ฟเวอร์ไม่ได้"
	actorID := i.Member.User.ID
	if targetID == actorID {
		return "คุณใช้คำสั่งนี้กับตัวเองไม่ได้", nil
	}
	guild, err := s.Guild(i.GuildID, discordgo.WithContext(ctx))
	if err != nil {
		return "", fmt.Errorf("read moderation guild: %w", err)
	}
	if guild == nil || guild.ID != i.GuildID || guild.OwnerID == "" {
		return "", errors.New("missing moderation guild or owner")
	}
	if targetID == guild.OwnerID {
		return hierarchyDenied, nil
	}

	roles := make(map[string]*discordgo.Role, len(guild.Roles))
	for _, role := range guild.Roles {
		if role != nil {
			roles[role.ID] = role
		}
	}
	everyone := roles[guild.ID]
	if everyone == nil {
		return "", errors.New("missing @everyone role in moderation guild")
	}
	actor, err := readModerationMember(ctx, s, guild.ID, actorID)
	if err != nil {
		return "", fmt.Errorf("read moderator: %w", err)
	}
	actorRank, actorPermissions, err := moderationRoles(actor, roles, everyone)
	if err != nil {
		return "", fmt.Errorf("read moderator roles: %w", err)
	}

	command := i.ApplicationCommandData().Name
	required := int64(discordgo.PermissionModerateMembers)
	switch command {
	case "ban":
		required = discordgo.PermissionBanMembers
	case "kick":
		required = discordgo.PermissionKickMembers
	}
	actorIsOwner := actorID == guild.OwnerID
	if !actorIsOwner && actorPermissions&(required|discordgo.PermissionAdministrator) == 0 {
		return "คุณไม่มีสิทธิ์ใช้คำสั่งนี้", nil
	}

	target, err := readModerationMember(ctx, s, guild.ID, targetID)
	if err != nil {
		// A ban may target a non-member, but only an explicit Unknown Member confirms absence.
		var restErr *discordgo.RESTError
		if errors.As(err, &restErr) && restErr.Response != nil && restErr.Response.StatusCode == http.StatusNotFound &&
			restErr.Message != nil && restErr.Message.Code == discordgo.ErrCodeUnknownMember {
			if command == "ban" {
				return "", nil
			}
			return "ไม่พบสมาชิกนี้ในเซิร์ฟเวอร์", nil
		}
		return "", fmt.Errorf("read moderation target: %w", err)
	}
	targetRank, targetPermissions, err := moderationRoles(target, roles, everyone)
	if err != nil {
		return "", fmt.Errorf("read moderation target roles: %w", err)
	}
	if !actorIsOwner && !actorRank.higherThan(targetRank) {
		return hierarchyDenied, nil
	}
	if required == discordgo.PermissionModerateMembers && targetPermissions&discordgo.PermissionAdministrator != 0 {
		return "คุณเปลี่ยนสถานะ Timeout ของผู้ดูแลระบบไม่ได้", nil
	}
	return "", nil
}

func readModerationMember(ctx context.Context, s *discordgo.Session, guildID, userID string) (*discordgo.Member, error) {
	// Decode directly because discordgo v0.29.0's GuildMember dereferences a nil result on malformed JSON.
	body, err := s.RequestWithBucketID(http.MethodGet, discordgo.EndpointGuildMember(guildID, userID), nil,
		discordgo.EndpointGuildMember(guildID, ""), discordgo.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	var member discordgo.Member
	if err := json.Unmarshal(body, &member); err != nil {
		return nil, err
	}
	if member.User == nil || member.User.ID != userID || member.Roles == nil {
		return nil, errors.New("incomplete moderation membership")
	}
	return &member, nil
}

type roleRank struct {
	id       uint64
	position int
}

func (r roleRank) higherThan(other roleRank) bool {
	// A zero ID represents @everyone. Discord ranks the smaller snowflake higher for equal positions.
	return r.id != 0 && (other.id == 0 || r.position > other.position ||
		(r.position == other.position && r.id < other.id))
}

func moderationRoles(member *discordgo.Member, roles map[string]*discordgo.Role, everyone *discordgo.Role) (roleRank, int64, error) {
	var highest roleRank
	permissions := everyone.Permissions
	for _, roleID := range member.Roles {
		if roleID == everyone.ID {
			continue
		}
		role := roles[roleID]
		id, err := strconv.ParseUint(roleID, 10, 64)
		if role == nil || err != nil || id == 0 {
			return roleRank{}, 0, fmt.Errorf("unknown guild role %q", roleID)
		}
		permissions |= role.Permissions
		rank := roleRank{id: id, position: role.Position}
		if rank.higherThan(highest) {
			highest = rank
		}
	}
	return highest, permissions, nil
}
