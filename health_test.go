package main

import (
	"github.com/bwmarrin/discordgo"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"personal-discord-bot/internal/storage"
)

func TestReadinessRequiresGatewayAndSQLite(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "health.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := readiness(t.Context(), store.SQL(), func() bool { return false }); err == nil {
		t.Fatal("reported readiness with gateway disconnected")
	}
	gatewayReady := func() bool { return true }
	if err := readiness(t.Context(), store.SQL(), gatewayReady); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SQL().Exec("DROP TABLE guild_modules"); err != nil {
		t.Fatal(err)
	}
	if err := readiness(t.Context(), store.SQL(), gatewayReady); err == nil {
		t.Fatal("reported readiness with missing database table")
	}
}
func TestHealthProbeFailureAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "health.db")
	if err := doctorDatabase(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("doctor created DB")
	}
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := doctorDatabase(path); err != nil {
		t.Fatal(err)
	}
	s := &discordgo.Session{}
	monitor := monitorGateway(s)
	monitor.hello = time.Now().Add(-5 * time.Minute)
	server := httptest.NewServer(healthHandler(db.SQL(), monitor))
	defer server.Close()
	check := func(ready bool, ack time.Time, reason string) {
		s.Lock()
		s.DataReady = ready
		s.LastHeartbeatAck = ack
		s.Unlock()
		err := probeHealth(t.Context(), server.URL+"/ready")
		if reason == "" && err != nil || reason != "" && (err == nil || !strings.Contains(err.Error(), reason)) {
			t.Fatalf("want %q got %v", reason, err)
		}
	}
	now := time.Now()
	check(false, now, "Gateway")
	s.Lock()
	monitor.hello = now.Add(-time.Second)
	s.Unlock()
	check(true, monitor.hello, "Gateway")
	for _, ack := range []time.Time{{}, now.Add(-3 * time.Minute), now.Add(time.Minute)} {
		check(true, ack, "Gateway")
	}
	check(true, now, "")
	if _, err := db.SQL().Exec("ALTER TABLE guild_modules RENAME TO offline"); err != nil {
		t.Fatal(err)
	}
	check(true, now, "SQLite")
	if err := doctorDatabase(path); err == nil {
		t.Fatal("doctor accepted missing table")
	}
	if _, err := db.SQL().Exec("ALTER TABLE offline RENAME TO guild_modules"); err != nil {
		t.Fatal(err)
	}
	check(true, now, "")
}
func TestDiagnosticsRejectPrivateOrInvalidInput(t *testing.T) {
	for _, content := range []string{"", "private-ticket-secret"} {
		path := filepath.Join(t.TempDir(), "invalid.db")
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if err := doctorDatabase(path); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal(err)
		}
	}
	for _, status := range []int{200, 503} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			w.Write([]byte("private-ticket-secret"))
		}))
		err := probeHealth(t.Context(), server.URL)
		server.Close()
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal(err)
		}
	}
}
