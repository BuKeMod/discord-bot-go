package feature

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/guildmodule"
	"personal-discord-bot/internal/storage"
)

type Dependencies struct {
	Config config.Config
	Store  *storage.Store
	BotID  string
}
type Execute func(context.Context, *discordgo.Session, *discordgo.InteractionCreate) (string, error)
type Command struct {
	Definition *discordgo.ApplicationCommand
	Execute    Execute
}
type Descriptor struct {
	ID             string
	Name           string
	Description    string
	Category       string
	Keywords       []string
	DefaultEnabled bool
	AlwaysEnabled  bool
}
type SettingsProvider interface {
	Render(context.Context, *discordgo.Session, *discordgo.InteractionCreate) error
	Handle(context.Context, *discordgo.Session, *discordgo.InteractionCreate) error
}
type HealthReport struct{ State, Detail string }
type HealthChecker interface {
	Check(context.Context, *discordgo.Session, string) HealthReport
}
type Module struct {
	GroupDisabled    func(guild string)
	Start            func(context.Context, *discordgo.Session) error
	Stop             func()
	Name             string
	Group            string
	AlwaysEnabled    bool
	Commands         []Command
	Intents          discordgo.Intent
	MemberAdd        func(*discordgo.Session, *discordgo.GuildMemberAdd)
	MemberRemove     func(*discordgo.Session, *discordgo.GuildMemberRemove)
	MemberUpdate     func(*discordgo.Session, *discordgo.GuildMemberUpdate)
	VoiceStateUpdate func(*discordgo.Session, *discordgo.VoiceStateUpdate)
	MessageCreate    func(*discordgo.Session, *discordgo.MessageCreate)
	MessageUpdate    func(*discordgo.Session, *discordgo.MessageUpdate)
	MessageDelete    func(*discordgo.Session, *discordgo.MessageDelete)
	GuildBanAdd      func(*discordgo.Session, *discordgo.GuildBanAdd)
	GuildBanRemove   func(*discordgo.Session, *discordgo.GuildBanRemove)
	ComponentHandler func(context.Context, *discordgo.Session, *discordgo.InteractionCreate) (bool, error)
	ComponentPrefix  string
	Descriptor       Descriptor
	Settings         SettingsProvider
	Health           HealthChecker
	AdminComponents  bool
}
type Registry struct {
	health          healthCache
	cancel          context.CancelFunc
	stops           []func()
	commands        map[string]Command
	commandOwners   map[string]Module
	componentOwners []Module
	modules         []Module
}

// Text creates a single public command using the standard group and interaction checks.
func Text(name, group, description, reply string) Module {
	return Module{Name: name, Group: group, Commands: []Command{{
		Definition: &discordgo.ApplicationCommand{Name: name, Description: description},
		Execute: func(context.Context, *discordgo.Session, *discordgo.InteractionCreate) (string, error) {
			return reply, nil
		},
	}}}
}

// CurrentRegistry exposes the running catalog to commands such as /help.
func CurrentRegistry(ctx context.Context) *Registry {
	r, _ := ctx.Value(registryKey{}).(*Registry)
	return r
}

func validKey(key string) bool {
	switch key {
	case "", "member_logs", "message_logs", "ticket_transcripts", "ticket_no_archive":
		return false
	}
	return len(key) <= 80 && !strings.ContainsAny(key, ": \t\r\n")
}

func New(modules ...Module) (*Registry, error) {
	modules = append([]Module(nil), modules...)
	r := &Registry{commands: map[string]Command{}, commandOwners: map[string]Module{}}
	names := map[string]bool{}
	ids := map[string]bool{}
	groups := map[string]bool{}
	for _, g := range guildmodule.Groups() {
		if !validKey(g.Key) || groups[g.Key] {
			return nil, fmt.Errorf("invalid or duplicate toggle group %q", g.Key)
		}
		groups[g.Key] = true
	}
	for idx := range modules {
		m := &modules[idx]
		hasExplicitID := m.Descriptor.ID != ""
		if m.Name == "" || names[m.Name] {
			return nil, fmt.Errorf("empty or duplicate feature: %q", m.Name)
		}
		names[m.Name] = true
		if m.Descriptor.ID == "" {
			m.Descriptor.ID = m.Name
		}
		if !validKey(m.Descriptor.ID) {
			return nil, fmt.Errorf("invalid feature ID %q", m.Descriptor.ID)
		}
		if ids[m.Descriptor.ID] {
			return nil, fmt.Errorf("duplicate feature ID: %q", m.Descriptor.ID)
		}
		ids[m.Descriptor.ID] = true
		if m.Descriptor.Name == "" {
			m.Descriptor.Name = m.Name
		}
		if m.Descriptor.AlwaysEnabled {
			m.AlwaysEnabled = true
		}
		if m.Group == "" && hasExplicitID && !m.AlwaysEnabled {
			m.Group = m.Descriptor.ID
		}
		if m.Group != "" && !m.AlwaysEnabled {
			if !validKey(m.Group) {
				return nil, fmt.Errorf("invalid toggle group %q", m.Group)
			}
			if _, shared := guildmodule.Lookup(m.Group); !shared && groups[m.Group] {
				return nil, fmt.Errorf("shared toggle group %q needs central metadata", m.Group)
			}
			groups[m.Group] = true
		}
		// Any registered feature group may be toggled dynamically.
		if m.ComponentPrefix != "" {
			if m.ComponentHandler == nil {
				return nil, fmt.Errorf("missing component handler in feature %s", m.Name)
			}
			for _, owner := range r.componentOwners {
				if strings.HasPrefix(m.ComponentPrefix, owner.ComponentPrefix) || strings.HasPrefix(owner.ComponentPrefix, m.ComponentPrefix) {
					return nil, fmt.Errorf("overlapping component prefixes in features %s and %s", owner.Name, m.Name)
				}
			}
			r.componentOwners = append(r.componentOwners, *m)
		}
		for _, c := range m.Commands {
			if c.Definition == nil || c.Definition.Name == "" || c.Execute == nil {
				return nil, fmt.Errorf("invalid command in feature %s", m.Name)
			}
			if _, exists := r.commands[c.Definition.Name]; exists {
				return nil, fmt.Errorf("duplicate command: %s", c.Definition.Name)
			}
			r.commands[c.Definition.Name] = c
			r.commandOwners[c.Definition.Name] = *m
		}
	}
	r.modules = modules
	return r, nil
}

// Catalog returns a stable snapshot of the registered modules.
func (r *Registry) Catalog() []Module {
	if r == nil {
		return nil
	}
	return append([]Module(nil), r.modules...)
}

// LookupFeature resolves a module by its stable descriptor ID.
func (r *Registry) LookupFeature(id string) (Module, bool) {
	if r == nil || id == "" {
		return Module{}, false
	}
	for _, m := range r.modules {
		if m.Descriptor.ID == id {
			return m, true
		}
	}
	return Module{}, false
}
func (r *Registry) Definitions() []*discordgo.ApplicationCommand {
	defs := make([]*discordgo.ApplicationCommand, 0, len(r.commands))
	for _, c := range r.commands {
		defs = append(defs, c.Definition)
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i].Name < defs[j].Name })
	return defs
}
func (r *Registry) Execute(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) (string, error) {
	c, ok := r.commands[i.ApplicationCommandData().Name]
	if !ok {
		return "คำสั่งนี้ไม่ได้เปิดใช้งาน", nil
	}
	if !CanUse(c.Definition, i.Member) {
		return "คุณไม่มีสิทธิ์ใช้คำสั่งนี้", nil
	}

	return c.Execute(context.WithValue(ctx, registryKey{}, r), s, i)
}

type registryKey struct{}

func CommandGroup(ctx context.Context, name string) string {
	if r, ok := ctx.Value(registryKey{}).(*Registry); ok {
		return r.commandOwners[name].Group
	}
	return ""
}

func (r *Registry) CommandGroup(name string) string {
	return toggleGroup(r.commandOwners[name])
}

func toggleGroup(m Module) string {
	if m.AlwaysEnabled {
		return ""
	}
	return m.Group
}

func (r *Registry) componentOwner(customID string) (Module, bool) {
	for _, m := range r.componentOwners {
		if strings.HasPrefix(customID, m.ComponentPrefix) {
			return m, true
		}
	}
	return Module{}, false
}

func (r *Registry) ComponentGroup(customID string) string {
	m, _ := r.componentOwner(customID)
	return toggleGroup(m)
}
func (r *Registry) Intents() discordgo.Intent {
	intents := discordgo.IntentsGuilds
	for _, m := range r.modules {
		intents |= m.Intents
	}
	return intents
}
func (r *Registry) MemberAdd(s *discordgo.Session, e *discordgo.GuildMemberAdd) {
	for _, m := range r.modules {
		if m.MemberAdd != nil {
			m.MemberAdd(s, e)
		}
	}
}
func (r *Registry) MemberRemove(s *discordgo.Session, e *discordgo.GuildMemberRemove) {
	for _, m := range r.modules {
		if m.MemberRemove != nil {
			m.MemberRemove(s, e)
		}
	}
}
func (r *Registry) MemberUpdate(s *discordgo.Session, e *discordgo.GuildMemberUpdate) {
	for _, m := range r.modules {
		if m.MemberUpdate != nil {
			m.MemberUpdate(s, e)
		}
	}
}
func (r *Registry) VoiceStateUpdate(s *discordgo.Session, e *discordgo.VoiceStateUpdate) {
	for _, m := range r.modules {
		if m.VoiceStateUpdate != nil {
			m.VoiceStateUpdate(s, e)
		}
	}
}
func (r *Registry) MessageCreate(s *discordgo.Session, e *discordgo.MessageCreate) {
	for _, m := range r.modules {
		if m.MessageCreate != nil {
			m.MessageCreate(s, e)
		}
	}
}
func (r *Registry) MessageUpdate(s *discordgo.Session, e *discordgo.MessageUpdate) {
	for _, m := range r.modules {
		if m.MessageUpdate != nil {
			m.MessageUpdate(s, e)
		}
	}
}
func (r *Registry) MessageDelete(s *discordgo.Session, e *discordgo.MessageDelete) {
	for _, m := range r.modules {
		if m.MessageDelete != nil {
			m.MessageDelete(s, e)
		}
	}
}
func (r *Registry) GuildBanAdd(s *discordgo.Session, e *discordgo.GuildBanAdd) {
	for _, m := range r.modules {
		if m.GuildBanAdd != nil {
			m.GuildBanAdd(s, e)
		}
	}
}
func (r *Registry) GuildBanRemove(s *discordgo.Session, e *discordgo.GuildBanRemove) {
	for _, m := range r.modules {
		if m.GuildBanRemove != nil {
			m.GuildBanRemove(s, e)
		}
	}
}
func (r *Registry) ExecuteComponent(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) error {
	if i == nil || i.Interaction == nil || i.Type != discordgo.InteractionMessageComponent {
		return nil
	}
	ctx = context.WithValue(ctx, registryKey{}, r)
	if owner, ok := r.componentOwner(i.MessageComponentData().CustomID); ok {
		if owner.AdminComponents {
			if i.GuildID == "" || i.Member == nil || i.Member.Permissions&discordgo.PermissionAdministrator == 0 {
				return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseChannelMessageWithSource, Data: &discordgo.InteractionResponseData{Content: "เฉพาะผู้ดูแลเซิร์ฟเวอร์ (Administrator) เท่านั้น", Flags: discordgo.MessageFlagsEphemeral}})
			}
		}
		_, err := owner.ComponentHandler(ctx, s, i)
		return err
	}
	for _, m := range r.modules {
		if m.ComponentHandler != nil && m.ComponentPrefix == "" {
			handled, err := m.ComponentHandler(ctx, s, i)
			if err != nil {
				return err
			}
			if handled {
				return nil
			}
		}
	}
	return nil
}
func Options(i *discordgo.InteractionCreate) map[string]string {
	result := map[string]string{}
	for _, o := range i.ApplicationCommandData().Options {
		if v, ok := o.Value.(string); ok {
			result[o.Name] = v
		}
	}
	return result
}
func Action(values ...string) *discordgo.ApplicationCommandOption {
	o := &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "action", Description: "เลือกสิ่งที่ต้องการทำ", Required: true}
	for _, v := range values {
		label := map[string]string{"set": "ตั้งค่า", "disable": "ปิดการใช้งาน", "show": "ดูการตั้งค่า", "add": "เพิ่ม", "list": "ดูรายการ", "remove": "นำออก", "allow": "อนุญาต", "deny": "ยกเลิกการอนุญาต", "panel": "วางปุ่มรับเรื่อง", "close": "ปิดคำขอ", "delete_archived": "ลบห้องที่เก็บประวัติแล้ว"}[v]
		if label == "" {
			label = v
		}
		o.Choices = append(o.Choices, &discordgo.ApplicationCommandOptionChoice{Name: label, Value: v})
	}
	return o
}

// Zero default permissions means administrator-only, matching Discord's defaults.
func CanUse(d *discordgo.ApplicationCommand, m *discordgo.Member) bool {
	if d.DefaultMemberPermissions == nil {
		return true
	}
	if m == nil {
		return false
	}
	if m.Permissions&discordgo.PermissionAdministrator != 0 {
		return true
	}
	required := *d.DefaultMemberPermissions
	return required != 0 && m.Permissions&required == required
}

// NotifyGroupDisabled ends active sessions immediately after the guild setting commits.
// An empty key indicates that the administrator disabled all toggleable groups.
func NotifyGroupDisabled(ctx context.Context, guild, key string) {
	r, _ := ctx.Value(registryKey{}).(*Registry)
	r.NotifyGroupDisabled(guild, key)
}

// NotifyGroupDisabled ends active sessions after a setting is disabled by any UI.
func (r *Registry) NotifyGroupDisabled(guild, key string) {
	if r == nil {
		return
	}
	for _, m := range r.modules {
		if m.GroupDisabled != nil && toggleGroup(m) != "" && (key == "" || key == m.Group) {
			m.GroupDisabled(guild)
		}
	}
}
