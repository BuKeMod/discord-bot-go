package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/features"
	"personal-discord-bot/internal/commands"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

// gate stops accepting work before waiting, avoiding Add/Wait races at shutdown.
type gate struct {
	mu      sync.Mutex
	closing bool
	wg      sync.WaitGroup
}

func (g *gate) run(fn func()) {
	g.mu.Lock()
	if g.closing {
		g.mu.Unlock()
		return
	}
	g.wg.Add(1)
	g.mu.Unlock()
	defer g.wg.Done()
	fn()
}
func (g *gate) stop() { g.mu.Lock(); g.closing = true; g.mu.Unlock(); g.wg.Wait() }

func run(ctx context.Context, args []string) error {
	return runWithConsole(ctx, args, interactive(), prompt)
}

func runWithConsole(ctx context.Context, args []string, tty bool, read func(context.Context, bool) (string, error)) error {
	if len(args) > 0 && (args[0] == "backup" || args[0] == "restore") {
		if err := databaseMaintenance(args); err != nil {
			return err
		}
		fmt.Println("ตรวจสอบและบันทึกฐานข้อมูลเรียบร้อยแล้ว")
		return nil
	}
	flags := flag.NewFlagSet("discord-bot", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "discord-bot [options]\ndiscord-bot backup -db PATH -out PATH\ndiscord-bot restore -from PATH -out PATH")
		flags.PrintDefaults()
	}
	wizard := flags.Bool("setup", false, "Verify and save credentials in .env, then exit")
	doctor := flags.Bool("doctor", false, "Check local settings, SQLite path and Discord access")
	version := flags.Bool("version", false, "Show build version and platform")
	preview := flags.Bool("plan", false, "Preview Discord command changes without writing")
	prune := flags.Bool("prune", false, "Delete obsolete slash commands in the target scope during sync")
	clearGuild := flags.Bool("clear-guild", false, "Remove guild slash commands after global sync")
	register := flags.Bool("register", false, "Register slash commands on Discord and exit")
	syncCommands := flags.Bool("sync-commands", tty && len(args) == 0, "Register slash commands on Discord and run the bot")
	clearGlobal := flags.Bool("clear-global", false, "Delete this app's global commands (may be combined with registration)")
	clearAll := flags.Bool("clear-all", false, "Delete ALL commands (both global and guild) and exit")
	global := flags.Bool("global", false, "Sync global commands without changing guild commands")
	listCmds := flags.Bool("list-commands", false, "List all active commands on Discord (both global and guild) and exit")
	check := flags.Bool("check", false, "Check local configuration and report command scope and required intents without connecting")
	envFile := flags.String("env-file", "", "Load settings from this file without environment overrides")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("ใช้ -help เพื่อดูตัวเลือก")
	}
	if *version {
		printVersion()
		return nil
	}
	if *clearAll && (*register || *syncCommands || *clearGlobal || *clearGuild || *prune || *global) {
		return errors.New("use -clear-all separately")
	}
	if *preview && (*clearAll || *listCmds || *doctor || *check || *wizard) {
		return errors.New("use -plan with sync options only")
	}
	if (*prune || *clearGuild) && !(*preview || *register || *syncCommands) {
		return errors.New("use -plan, -register or -sync-commands")
	}
	canSetup := !*preview && !*clearGuild && !*prune && tty && *envFile == "" && !*check && !*doctor && !*register && !*listCmds && !*clearGlobal && !*clearAll && !*global
	if *wizard && !canSetup {
		return errors.New("ใช้ -setup แยกใน terminal ที่โต้ตอบได้")
	}
	if *check && *doctor {
		return errors.New("เลือก -check สำหรับออฟไลน์ หรือ -doctor สำหรับตรวจ Discord ด้วย")
	}
	var save func() error
	var c config.Config
	var err error
	if *wizard {
		c, save, err = setup(ctx, read)
	} else if *envFile == "" {
		c, err = config.Load()
		if errors.Is(err, config.ErrCredentials) && canSetup && *syncCommands {
			c, save, err = setup(ctx, read)
		}
	} else {
		c, err = config.LoadFile(*envFile)
	}
	if err != nil {
		return err
	}
	if (*register || *syncCommands || *preview) && !*check && !*doctor {
		globalScope := *global || c.GlobalCommands
		if (*clearGlobal && globalScope) || (*clearGuild && !globalScope) {
			return errors.New("cannot clear the target scope")
		}
		if (!globalScope || *clearGuild) && !config.Snowflake(c.GuildID) {
			return errors.New("guild sync requires a valid DISCORD_GUILD_ID")
		}
	}
	if *check || *doctor {
		registry, err := features.New(feature.Dependencies{Config: c})
		if err != nil {
			return err
		}
		scope := "guild"
		if *global || c.GlobalCommands {
			scope = "global"
		}
		intents := registry.Intents()
		var names []string
		for _, command := range registry.Definitions() {
			names = append(names, command.Name)
		}
		if *doctor {
			if err := checkDatabase(c.DBPath); err != nil {
				return fmt.Errorf("เขียน SQLite ไม่ได้ ตรวจ DB_PATH และสิทธิ์โฟลเดอร์: %w", err)
			}
		}
		showIntents(intents)
		slog.Info("local configuration is valid",
			"scope", scope, "guild", c.GuildID, "db_path", c.DBPath, "commands", names,
			"requires_server_members_intent", intents&discordgo.IntentsGuildMembers != 0,
			"requires_message_content_intent", intents&discordgo.IntentsMessageContent != 0)
		if *check {
			return nil
		}
	}
	s, err := discordgo.New("Bot " + c.Token)
	if err != nil {
		return err
	}
	s.Client = &http.Client{Timeout: 15 * time.Second}
	s.MaxRestRetries = 1
	s.State.MaxMessageCount = 0
	s.State.TrackMembers = false
	s.State.TrackPresences = false
	s.State.TrackVoice = false
	me, err := s.User("@me", discordgo.WithContext(ctx))
	if err != nil {
		return discordError(err, "ยืนยันตัวตนกับ Discord")
	}
	if *doctor || save != nil {
		if !c.MultiGuild {
			guild, err := s.Guild(c.GuildID, discordgo.WithContext(ctx))
			if err != nil {
				return discordError(err, "ตรวจ Server ID")
			}
			if guild.ID != c.GuildID {
				return errors.New("Server ID ไม่ตรงกับข้อมูลจาก Discord")
			}
			slog.Info("Discord guild accessible", "guild", guild.ID)
		} else {
			slog.Info("MULTI_GUILD เปิดอยู่ ข้ามการตรวจรายเซิร์ฟเวอร์")
		}
		if save != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := save(); err != nil {
				return fmt.Errorf("บันทึก .env ไม่ได้ ตรวจสิทธิ์โฟลเดอร์: %w", err)
			}
			slog.Info("บันทึก .env แล้ว เก็บไฟล์นี้ไว้เป็นส่วนตัว")
			if !*wizard {
				c, err = config.Load()
				if err != nil {
					return err
				}
			}
		}
	}
	slog.Info("authenticated as", "bot_username", me.Username, "bot_id", me.ID)
	if *wizard || *doctor {
		return nil
	}
	if *listCmds {
		return commands.ListCommands(s, me.ID, c.GuildID)
	}
	if *clearAll {
		return commands.ClearAll(s, me.ID, c.GuildID)
	}
	if *clearGlobal && !*register && !*syncCommands && !*preview {
		return commands.ClearGlobal(s, me.ID)
	}
	registerCommands := func(registry *feature.Registry) error {
		return commands.Sync(s, me.ID, c.GuildID, registry, commands.SyncOptions{
			Global: *global || c.GlobalCommands, Preview: *preview, Prune: *prune, ClearGlobal: *clearGlobal, ClearGuild: *clearGuild,
		})
	}
	if *register || *preview {
		registry, err := features.New(feature.Dependencies{Config: c, BotID: me.ID})
		if err != nil {
			return err
		}
		return registerCommands(registry)
	}
	store, err := storage.Open(c.DBPath)
	if err != nil {
		return err
	}
	defer store.Close()
	registry, err := features.New(feature.Dependencies{Config: c, Store: store, BotID: me.ID})
	if err != nil {
		return err
	}
	if err = registry.Start(context.Background(), s); err != nil {
		return err
	}
	defer registry.Stop()
	s.Identify.Intents = registry.Intents()
	h := &commands.Handler{Registry: registry, Config: c, Store: store}
	var work gate
	s.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) { work.run(func() { h.Handle(s, i) }) })
	s.AddHandler(func(s *discordgo.Session, e *discordgo.GuildMemberAdd) {
		if e == nil || e.Member == nil || (!c.MultiGuild && e.GuildID != c.GuildID) {
			return
		}
		work.run(func() { registry.MemberAdd(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.GuildMemberRemove) {
		if e == nil || e.Member == nil || (!c.MultiGuild && e.GuildID != c.GuildID) {
			return
		}
		work.run(func() { registry.MemberRemove(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.GuildMemberUpdate) {
		if e == nil || e.Member == nil || (!c.MultiGuild && e.GuildID != c.GuildID) {
			return
		}
		work.run(func() { registry.MemberUpdate(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.VoiceStateUpdate) {
		if e == nil || e.VoiceState == nil || (!c.MultiGuild && e.GuildID != c.GuildID) {
			return
		}
		work.run(func() { registry.VoiceStateUpdate(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.MessageCreate) {
		if e == nil || e.Message == nil || (!c.MultiGuild && e.GuildID != c.GuildID) {
			return
		}
		work.run(func() { registry.MessageCreate(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.MessageUpdate) {
		if e == nil || e.Message == nil || (!c.MultiGuild && e.GuildID != c.GuildID) {
			return
		}
		work.run(func() { registry.MessageUpdate(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.MessageDelete) {
		if e == nil || e.Message == nil || (!c.MultiGuild && e.GuildID != c.GuildID) {
			return
		}
		work.run(func() { registry.MessageDelete(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.GuildBanAdd) {
		if e == nil || e.User == nil || (!c.MultiGuild && e.GuildID != c.GuildID) {
			return
		}
		work.run(func() { registry.GuildBanAdd(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.GuildBanRemove) {
		if e == nil || e.User == nil || (!c.MultiGuild && e.GuildID != c.GuildID) {
			return
		}
		work.run(func() { registry.GuildBanRemove(s, e) })
	})

	s.AddHandler(func(s *discordgo.Session, r *discordgo.Ready) {
		slog.Info("gateway ready", "bot_username", r.User.Username, "bot_id", r.User.ID)
		if c.BotStatus != "" {
			if err := s.UpdateListeningStatus(c.BotStatus); err != nil {
				slog.Warn("failed to set bot listening status", "error", err)
			}
		}
	})
	s.AddHandler(func(_ *discordgo.Session, _ *discordgo.Disconnect) {
		slog.Warn("gateway disconnected; automatic reconnect enabled")
	})
	if err = s.Open(); err != nil {
		showIntents(registry.Intents())
		return fmt.Errorf("เปิด Discord Gateway ไม่ได้ ตรวจเครือข่ายและ Privileged Gateway Intents: %w", err)
	}
	if *syncCommands {
		err = registerCommands(registry)
	}
	if err == nil {
		err = notifyReady()
	}
	if err != nil {
		work.stop()
		_ = s.Close()
		return err
	}
	if tty {
		fmt.Println("บอทพร้อมแล้ว ลอง /ping ใน Discord กด Ctrl+C เพื่อหยุด")
	}
	slog.Info("bot started", "multi_guild", c.MultiGuild, "guild", c.GuildID, "welcome_enabled", c.WelcomeEnabled)
	<-ctx.Done()
	slog.Info("shutting down")
	work.stop()
	registry.Stop()
	return s.Close()
}

func notifyReady() error {
	socket := os.Getenv("NOTIFY_SOCKET")
	if socket == "" {
		return nil
	}
	conn, err := net.DialTimeout("unixgram", socket, 5*time.Second)
	if err != nil {
		return fmt.Errorf("open systemd notification socket: %w", err)
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("READY=1")); err != nil {
		return fmt.Errorf("notify systemd of gateway readiness: %w", err)
	}
	return nil
}
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error("bot stopped", "error", err)
		if len(os.Args) == 1 && interactive() && ctx.Err() == nil {
			fmt.Println("กด Enter เพื่อปิด")
			_, _ = fmt.Scanln()
		}
		os.Exit(1)
	}
}
