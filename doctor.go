package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/storage"
)

func doctorDatabase(path string) error {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		slog.Warn("ยังไม่มีฐานข้อมูล ถ้าเคยใช้บอทแล้ว ให้ตรวจโฟลเดอร์ข้อมูลและ DB_PATH ก่อนเปิด")
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("SQLite database is unavailable or empty")
	}
	if err := storage.CheckDatabase(path); err != nil {
		return err
	}
	slog.Info("SQLite integrity and settings read OK")
	return nil
}

func doctorGateway(ctx context.Context, s *discordgo.Session) error {
	s.ShouldReconnectOnError = false
	monitor := monitorGateway(s)
	if err := s.Open(); err != nil {
		return errors.New("Discord Gateway connection failed")
	}
	defer s.Close()
	timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-timeout.Done():
			return errors.New("Discord Gateway heartbeat acknowledgement not received")
		case <-ticker.C:
			if monitor.ready() {
				slog.Info("Discord Gateway heartbeat OK")
				return nil
			}
		}
	}
}
