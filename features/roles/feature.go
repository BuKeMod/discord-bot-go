package roles

import (
	"context"
	"fmt"
	"hash/fnv"
	"log/slog"
	"sync"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
)

type handler struct {
	feature.Dependencies
	roleLocks [64]sync.Mutex
}

func (h *handler) lockRole(guild, role string) func() {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(guild + ":" + role))
	lock := &h.roleLocks[hash.Sum32()%uint32(len(h.roleLocks))]
	lock.Lock()
	return lock.Unlock
}

func New(d feature.Dependencies) feature.Module {
	m := feature.Module{Name: "roles", Group: "roles"}
	h := &handler{Dependencies: d}
	admin := int64(discordgo.PermissionAdministrator)
	role := func() *discordgo.ApplicationCommandOption {
		return &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionRole, Name: "role", Description: "ยศที่ต้องการ", Required: true}
	}
	m.Commands = []feature.Command{
		{Definition: &discordgo.ApplicationCommand{Name: "role", Description: "รับหรือถอดยศที่ผู้ดูแลอนุญาตให้เลือกเอง", Options: []*discordgo.ApplicationCommandOption{feature.Action("add", "remove"), role()}}, Execute: h.change},
		{Definition: &discordgo.ApplicationCommand{Name: "roleconfig", Description: "ตั้งค่ายศที่สมาชิกเลือกรับได้เอง", DefaultMemberPermissions: &admin, Options: []*discordgo.ApplicationCommandOption{feature.Action("allow", "deny"), role()}}, Execute: h.configure},
	}
	return m
}
func (h *handler) change(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	opts := feature.Options(i)

	if opts["action"] != "add" && opts["action"] != "remove" {
		return "กรุณาเลือกการทำงานอีกครั้ง", nil
	}
	allowed, err := h.Store.Allowed(ctx, i.GuildID, opts["role"])
	if err != nil {
		return "", err
	}
	if !allowed {
		return "ผู้ดูแลยังไม่อนุญาตให้เลือกยศนี้", nil
	}
	if err := h.checkRole(ctx, s, i.GuildID, opts["role"]); err != nil {
		return err.Error(), nil
	}
	unlock := h.lockRole(i.GuildID, opts["role"])
	defer unlock()
	allowed, err = h.Store.Allowed(ctx, i.GuildID, opts["role"])
	if err != nil {
		return "", err
	}
	if !allowed {
		return "ผู้ดูแลยังไม่อนุญาตให้เลือกยศนี้", nil
	}
	if opts["action"] == "add" {
		err = s.GuildMemberRoleAdd(i.GuildID, i.Member.User.ID, opts["role"], discordgo.WithContext(ctx))
	} else {
		err = s.GuildMemberRoleRemove(i.GuildID, i.Member.User.ID, opts["role"], discordgo.WithContext(ctx))
	}
	if err != nil {
		return "", err
	}
	slog.Info("self role changed", "guild", i.GuildID, "role", opts["role"], "actor", i.Member.User.ID, "action", opts["action"])
	return "อัปเดตยศแล้ว", nil
}
func (h *handler) configure(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	opts := feature.Options(i)
	if opts["action"] == "deny" {
		unlock := h.lockRole(i.GuildID, opts["role"])
		defer unlock()
		return "นำยศออกจากรายการที่อนุญาตแล้ว", h.Store.Allow(ctx, i.GuildID, opts["role"], false)
	}
	if opts["action"] != "allow" {
		return "กรุณาเลือกการทำงานอีกครั้ง", nil
	}
	if err := h.checkRole(ctx, s, i.GuildID, opts["role"]); err != nil {
		return err.Error(), nil
	}
	unlock := h.lockRole(i.GuildID, opts["role"])
	defer unlock()
	slog.Info("role allowlist updated", "guild", i.GuildID, "role", opts["role"], "actor", i.Member.User.ID)
	return "อนุญาตให้สมาชิกเลือกยศนี้แล้ว", h.Store.Allow(ctx, i.GuildID, opts["role"], true)

}

// Zero-permission roles fail closed even when Discord introduces new permission bits.
func SafeRole(role *discordgo.Role, guild string, botPosition int) bool {
	return role != nil && role.ID != guild && !role.Managed && role.Permissions == 0 && role.Position < botPosition
}
func (h *handler) checkRole(ctx context.Context, s *discordgo.Session, guild, id string) error {
	bot, err := s.GuildMember(guild, h.BotID, discordgo.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("อ่านสิทธิ์บอทไม่สำเร็จ")
	}
	roles, err := s.GuildRoles(guild, discordgo.WithContext(ctx))
	if err != nil || bot == nil {
		return fmt.Errorf("อ่านข้อมูลยศไม่ได้")
	}
	pos := 0
	permissions := int64(0)
	var target *discordgo.Role
	for _, r := range roles {
		if r.ID == id {
			target = r
		}
		owned := r.ID == guild
		for _, id := range bot.Roles {
			if id == r.ID {
				owned = true
			}
		}
		if owned {
			permissions |= r.Permissions
			if r.Position > pos {
				pos = r.Position
			}
		}
	}
	if permissions&(discordgo.PermissionManageRoles|discordgo.PermissionAdministrator) == 0 {
		return fmt.Errorf("บอตต้องมีสิทธิ์จัดการยศ")
	}
	if !SafeRole(target, guild, pos) {
		return fmt.Errorf("เลือกยศทั่วไปที่ไม่มีสิทธิ์ระดับเซิร์ฟเวอร์และอยู่ต่ำกว่ายศบอต ห้ามเลือกยศที่ระบบจัดการหรือ @everyone")
	}
	return nil
}
