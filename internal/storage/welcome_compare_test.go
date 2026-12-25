package storage

import (
	"context"
	"path/filepath"
	"testing"
)

func TestCompareAndSetWelcomeRejectsConcurrentUpdate(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	old := Welcome{}
	first := Welcome{Channel: "a", Message: "first"}
	ok, err := s.CompareAndSetWelcome(ctx, "guild", old, first)
	if err != nil || !ok {
		t.Fatalf("initial: %v %v", ok, err)
	}
	if err := s.SetWelcome(ctx, "guild", Welcome{Channel: "b", Message: "from discord"}); err != nil {
		t.Fatal(err)
	}
	ok, err = s.CompareAndSetWelcome(ctx, "guild", first, Welcome{Channel: "a", Message: "stale"})
	if err != nil || ok {
		t.Fatalf("stale: %v %v", ok, err)
	}
	got, err := s.Welcome(ctx, "guild")
	if err != nil || got.Channel != "b" || got.Message != "from discord" {
		t.Fatalf("got %+v %v", got, err)
	}
}
