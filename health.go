package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

const healthAddress = "127.0.0.1:8765"

func readiness(ctx context.Context, db *sql.DB, gateway func() bool) error {
	if !gateway() {
		return errors.New("Discord Gateway is not ready")
	}
	var found int
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM guild_modules)").Scan(&found); err != nil {
		return errors.New("SQLite is not ready")
	}
	return nil
}

// DiscordGo seeds LastHeartbeatAck at HELLO. Connect is called under the
// session lock before the heartbeat and reader goroutines start on every Open.
// Keep feature work asynchronous so synchronous event dispatch never waits
// for a REST call or for the session lock.
type gatewayMonitor struct {
	session *discordgo.Session
	hello   time.Time
}

func monitorGateway(s *discordgo.Session) *gatewayMonitor {
	m := &gatewayMonitor{session: s}
	s.SyncEvents = true
	s.AddHandler(func(_ *discordgo.Session, _ *discordgo.Connect) {
		m.hello = s.LastHeartbeatAck
		// Do not let a coarse Windows clock stamp HELLO and the first ACK identically.
		if !time.Now().After(m.hello) {
			time.Sleep(time.Millisecond)
		}
	})
	return m
}

func (m *gatewayMonitor) ready() bool {
	s := m.session
	s.RLock()
	defer s.RUnlock()
	ack := s.LastHeartbeatAck
	age := time.Since(ack)
	return s.DataReady && !m.hello.IsZero() && ack.After(m.hello) && age >= 0 && age < 2*time.Minute
}

func serveHealth(db *sql.DB, monitor *gatewayMonitor) (*http.Server, error) {
	listener, err := net.Listen("tcp4", healthAddress)
	if err != nil {
		return nil, err
	}
	server := &http.Server{ReadHeaderTimeout: 2 * time.Second, WriteTimeout: 4 * time.Second}
	server.Handler = healthHandler(db, monitor)
	go server.Serve(listener)
	return server, nil
}
func healthHandler(db *sql.DB, monitor *gatewayMonitor) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/ready" {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := readiness(ctx, db, monitor.ready); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ready")
	})
}

func checkHealth(ctx context.Context) error {
	return probeHealth(ctx, "http://"+healthAddress+"/ready")
}
func probeHealth(ctx context.Context, url string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout:       3 * time.Second,
		Transport:     &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("readiness probe failed: %w", err)
	}
	defer response.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(response.Body, 128))
	message := strings.TrimSpace(string(body))
	if readErr != nil || len(body) >= 128 || response.StatusCode != http.StatusOK || message != "ready" {
		if response.StatusCode == http.StatusServiceUnavailable && (message == "Discord Gateway is not ready" || message == "SQLite is not ready") {
			return errors.New(message)
		}
		return fmt.Errorf("bot is not ready (HTTP %d)", response.StatusCode)
	}
	fmt.Println("bot is ready")
	return nil
}

func waitForHealth(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		err := checkHealth(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-ticker.C:
		}
	}
}
