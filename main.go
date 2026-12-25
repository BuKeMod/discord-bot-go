package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/features"
	"personal-discord-bot/internal/commands"
	"personal-discord-bot/internal/config"
	"personal-discord-bot/internal/dashboard"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/guildmodule"
	"personal-discord-bot/internal/storage"
)

func run(ctx context.Context, args []string) error {
	return runWithConsole(ctx, args, interactive(), prompt)
}

func runWithConsole(ctx context.Context, args []string, tty bool, read func(context.Context, bool) (string, error)) error {
	if len(args) > 0 && args[0] == "reset" {
		return databaseReset(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "status" {
		return databaseStatus(args[1:], os.Stdout)
	}
	if len(args) > 0 && (args[0] == "backup" || args[0] == "restore") {
		if err := databaseMaintenance(args); err != nil {
			return err
		}
		fmt.Println("ตรวจสอบและบันทึกฐานข้อมูลเรียบร้อยแล้ว")
		return nil
	}
	flags := flag.NewFlagSet("discord-bot", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "discord-bot status -db PATH")
		fmt.Fprintln(flags.Output(), "discord-bot reset -db PATH -backup NEW_PATH -confirm RESET")
		fmt.Fprintln(flags.Output(), "discord-bot [--data-dir PATH] [options]\ndiscord-bot update [BINARY SHA256SUMS]\ndiscord-bot rollback --yes\ndiscord-bot backup -db PATH -out PATH\ndiscord-bot restore -from PATH -out PATH")
		flags.PrintDefaults()
	}
	wizard := flags.Bool("setup", false, "Verify and save credentials in .env, then exit")
	doctor := flags.Bool("doctor", false, "Check local settings, SQLite path and Discord access")
	probeDB := flags.String("probe-db", "", "Test a disposable database copy with -doctor")
	health := flags.Bool("health", false, "Check readiness of the running local bot")
	serveReadiness := flags.Bool("serve-health", false, "Serve readiness on 127.0.0.1:8765")
	serveDashboard := flags.Bool("dashboard", false, "Serve the dashboard on localhost (requires Discord OAuth credentials)")
	dashboardPort := flags.Int("dashboard-port", 8080, "Local dashboard port")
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
	if *health {
		return checkHealth(ctx)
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
	if *probeDB != "" && ((!*doctor && !*check) || *envFile == "") {
		return errors.New("-probe-db requires -check or -doctor and -env-file")
	}
	var save func() error
	var c config.Config
	var err error
	if *wizard {
		c, save, err = setup(ctx, read)
	} else if *envFile == "" {
		c, err = config.LoadWithGroups(configuredFeatureGroups())
		if errors.Is(err, config.ErrCredentials) && canSetup && *syncCommands {
			c, save, err = setup(ctx, read)
		}
	} else {
		c, err = config.LoadFileWithGroups(*envFile, configuredFeatureGroups())
	}
	for _, name := range c.Warnings {
		slog.Warn("ไม่รู้จักชื่อ ENV ตรวจการสะกด", "name", name)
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
		if *probeDB != "" {
			c.DBPath = *probeDB
		}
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
			if *probeDB == "" {
				if err := doctorDatabase(c.DBPath); err != nil {
					return err
				}
			}
			if err := checkDatabase(c.DBPath); err != nil {
				return fmt.Errorf("เขียน SQLite ไม่ได้ ตรวจ DB_PATH และสิทธิ์โฟลเดอร์: %w", err)
			}
		}
		showIntents(intents)
		slog.Info("ค่าจาก ENV ใช้เริ่มต้นเท่านั้น บอทตรวจสิทธิ์ Intent จาก Discord เมื่อเปิดระบบ")
		slog.Info("local configuration is valid",
			"scope", scope, "guild", c.GuildID, "db_path", c.DBPath, "commands", names,
			"requires_server_members_intent", intents&discordgo.IntentsGuildMembers != 0,
			"requires_message_content_intent", intents&discordgo.IntentsMessageContent != 0)
		if *check {
			if *probeDB != "" {
				db, err := storage.Open(*probeDB)
				if err != nil {
					return err
				}
				defer db.Close()
				return readiness(ctx, db.SQL(), func() bool { return true })
			}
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
			fmt.Printf("เชิญบอทเข้า Discord https://discord.com/oauth2/authorize?client_id=%s&scope=bot%%20applications.commands\n", me.ID)
			if !*wizard {
				c, err = config.Load()
				if err != nil {
					return err
				}
			}
		}
	}
	if *serveDashboard && (c.DashboardClientID != me.ID || c.DashboardClientSecret == "" || *dashboardPort < 1 || *dashboardPort > 65535) {
		return errors.New("dashboard requires DASHBOARD_CLIENT_ID matching the bot application ID, DASHBOARD_CLIENT_SECRET and a valid port")
	}
	slog.Info("authenticated as", "bot_username", me.Username, "bot_id", me.ID)
	if *doctor {
		c = runtimeConfig(ctx, s, c)
		if *probeDB != "" {
			db, err := storage.Open(*probeDB)
			if err != nil {
				return err
			}
			defer db.Close()
			if err := readiness(ctx, db.SQL(), func() bool { return true }); err != nil {
				return err
			}
		}
		registry, err := features.New(feature.Dependencies{Config: c, BotID: me.ID})
		if err != nil {
			return err
		}
		s.Identify.Intents = registry.Intents()
		return doctorGateway(ctx, s)
	}
	if *wizard {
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
	configureGuilds(store, c)
	c = runtimeConfig(ctx, s, c)
	registry, err := features.New(feature.Dependencies{Config: c, Store: store, BotID: me.ID})
	if err != nil {
		return err
	}
	moduleDefaults := make(map[string]bool)
	for _, module := range registry.Catalog() {
		if module.Group != "" && !module.AlwaysEnabled {
			if _, builtIn := guildmodule.Lookup(module.Group); builtIn {
				continue
			}
			moduleDefaults[module.Group] = module.Descriptor.DefaultEnabled
		}
	}
	store.RegisterModules(moduleDefaults)
	if err = registry.Start(context.Background(), s); err != nil {
		return err
	}
	defer registry.Stop()
	s.Identify.Intents = registry.Intents()
	s.State.TrackVoice = s.Identify.Intents&discordgo.IntentsGuildVoiceStates != 0
	h := &commands.Handler{Registry: registry, Config: c, Store: store}
	events := newGate("events", 16, 64)
	interactions := newGate("interactions", 8, 8)
	stopWork := func() {
		interactions.stop()
		events.stop()
	}
	monitor := monitorGateway(s)
	s.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		if i != nil && i.Interaction != nil {
			interactions.run(i.ID, func() { h.Handle(s, i) })
		}
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.GuildMemberAdd) {
		if e == nil || e.Member == nil || e.User == nil || !store.GuildAllowed(e.GuildID) {
			return
		}
		events.run(e.GuildID+":"+e.User.ID, func() { registry.MemberAdd(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.GuildMemberRemove) {
		if e == nil || e.Member == nil || e.User == nil || !store.GuildAllowed(e.GuildID) {
			return
		}
		events.run(e.GuildID+":"+e.User.ID, func() { registry.MemberRemove(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.GuildMemberUpdate) {
		if e == nil || e.Member == nil || e.User == nil || !store.GuildAllowed(e.GuildID) {
			return
		}
		events.run(e.GuildID+":"+e.User.ID, func() { registry.MemberUpdate(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.VoiceStateUpdate) {
		if e == nil || e.VoiceState == nil || !store.GuildAllowed(e.GuildID) {
			return
		}
		events.run(e.GuildID+":"+e.UserID, func() { registry.VoiceStateUpdate(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.MessageCreate) {
		if e == nil || e.Message == nil || !store.GuildAllowed(e.GuildID) {
			return
		}
		events.run(e.GuildID+":"+e.ChannelID, func() { registry.MessageCreate(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.MessageUpdate) {
		if e == nil || e.Message == nil || !store.GuildAllowed(e.GuildID) {
			return
		}
		events.run(e.GuildID+":"+e.ChannelID, func() { registry.MessageUpdate(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.MessageDelete) {
		if e == nil || e.Message == nil || !store.GuildAllowed(e.GuildID) {
			return
		}
		events.run(e.GuildID+":"+e.ChannelID, func() { registry.MessageDelete(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.GuildBanAdd) {
		if e == nil || e.User == nil || !store.GuildAllowed(e.GuildID) {
			return
		}
		events.run(e.GuildID+":"+e.User.ID, func() { registry.GuildBanAdd(s, e) })
	})
	s.AddHandler(func(s *discordgo.Session, e *discordgo.GuildBanRemove) {
		if e == nil || e.User == nil || !store.GuildAllowed(e.GuildID) {
			return
		}
		events.run(e.GuildID+":"+e.User.ID, func() { registry.GuildBanRemove(s, e) })
	})

	s.AddHandler(func(s *discordgo.Session, r *discordgo.Ready) {
		slog.Info("gateway ready", "bot_username", r.User.Username, "bot_id", r.User.ID)
		if c.BotStatus != "" {
			events.run("presence", func() {
				if err := s.UpdateListeningStatus(c.BotStatus); err != nil {
					slog.Warn("failed to set bot listening status", "error", err)
				}
			})
		}
	})
	s.AddHandler(func(_ *discordgo.Session, _ *discordgo.Disconnect) {
		slog.Warn("gateway disconnected; automatic reconnect enabled")
	})
	if err = s.Open(); err != nil {
		stopWork()
		showIntents(registry.Intents())
		return fmt.Errorf("เปิด Discord Gateway ไม่ได้ ตรวจเครือข่ายและ Privileged Gateway Intents: %w", err)
	}
	if *syncCommands {
		err = registerCommands(registry)
	}
	var dashboardServer *http.Server
	if err == nil && *serveDashboard {
		var app *dashboard.Server
		app, err = dashboard.New(dashboard.Config{ClientID: c.DashboardClientID, ClientSecret: c.DashboardClientSecret, Port: *dashboardPort, BotID: me.ID, BotConfig: c, Ready: func(ctx context.Context) error { return readiness(ctx, store.SQL(), monitor.ready) }}, s, store, registry)
		if err == nil {
			dashboardServer, err = app.Listen()
			if err == nil {
				defer dashboardServer.Close()
				slog.Info("local dashboard started", "address", fmt.Sprintf("http://127.0.0.1:%d", *dashboardPort))
			}
		}
	}
	if err == nil {
		if *serveReadiness {
			var server *http.Server
			server, err = serveHealth(store.SQL(), monitor)
			if err == nil {
				defer server.Close()
				err = waitForHealth(ctx)
			}
		}
		if err == nil {
			err = notifyReady()
		}
	}
	if err != nil {
		stopWork()
		_ = s.Close()
		return err
	}
	if tty {
		fmt.Println("บอทพร้อมแล้ว ลอง /ping ใน Discord กด Ctrl+C เพื่อหยุด")
	}
	slog.Info("bot started", "multi_guild", c.MultiGuild, "guild", c.GuildID, "members_intent", c.WelcomeEnabled)
	<-ctx.Done()
	slog.Info("shutting down")
	if dashboardServer != nil {
		_ = dashboardServer.Close()
	}
	stopWork()
	registry.Stop()
	return s.Close()
}

func configuredFeatureGroups() []string {
	r, err := features.New(feature.Dependencies{})
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	for _, m := range r.Catalog() {
		if m.Group != "" && !m.AlwaysEnabled {
			seen[m.Group] = true
		}
	}
	groups := make([]string, 0, len(seen))
	for key := range seen {
		groups = append(groups, key)
	}
	return groups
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
	if err := launch(ctx, os.Args[1:]); err != nil {
		slog.Error("bot stopped", "error", err)
		if len(os.Args) == 1 && interactive() && ctx.Err() == nil {
			fmt.Println("กด Enter เพื่อปิด")
			_, _ = fmt.Scanln()
		}
		os.Exit(1)
	}
}

// Apply owner limits before starting any feature, including recovery workers.
func configureGuilds(store *storage.Store, c config.Config) {
	allowed := c.AllowedGuilds
	configure := store.ConfigureMultiGuilds
	if !c.MultiGuild {
		allowed = []string{c.GuildID}
		configure = store.ConfigureGuilds
	}
	configure(allowed, c.DeniedModules, map[string]bool{
		"welcome":            c.WelcomeEnabled,
		"roles":              false, // v1.0.0 also required explicit guild opt-in.
		"member_logs":        c.MemberLogsEnabled,
		"message_logs":       c.MessageLogsEnabled,
		"ticket_transcripts": c.HasMessageContent(),
	})
}

// Discord application flags describe available gateway capabilities. They
// never determine which guild opts into logging or archiving.
func runtimeConfig(ctx context.Context, s *discordgo.Session, c config.Config) config.Config {
	endpoint := discordgo.EndpointApplication("@me")
	body, err := s.RequestWithBucketID(http.MethodGet, endpoint, nil, endpoint, discordgo.WithContext(ctx))
	var app discordgo.Application
	if err != nil || json.Unmarshal(body, &app) != nil {
		slog.Warn("ตรวจ Discord Application ไม่ได้ ระงับฟีเจอร์ที่ต้องใช้ privileged intents ชั่วคราว ลองเปิดบอทใหม่")
		app = discordgo.Application{}
	}
	// https://docs.discord.com/developers/resources/application#application-object-application-flags
	const members = (1 << 14) | (1 << 15)
	const content = (1 << 18) | (1 << 19)
	c.WelcomeEnabled = app.Flags&members != 0
	c.MemberLogsEnabled = c.WelcomeEnabled
	c.TicketTranscriptsEnabled = app.Flags&content != 0
	c.MessageLogsEnabled = c.TicketTranscriptsEnabled
	slog.Info("Discord Gateway intents", "members", c.WelcomeEnabled, "message_content", c.MessageLogsEnabled)
	return c
}
