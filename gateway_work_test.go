package main

import (
	"testing"
	"time"
)

func TestGatewayWorkEnforcesOrderAndCapacity(t *testing.T) {
	g := newGate("fixture", 2, 2)
	defer g.stop()
	started := make(chan struct{})
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	order := make(chan int, 3)
	if !g.run("voice-user", func() {
		close(started)
		<-release
		order <- 1
	}) {
		t.Fatal("initial event rejected")
	}
	<-started
	if !g.run("voice-user", func() { order <- 2 }) || !g.run("voice-user", func() { order <- 3 }) {
		t.Fatal("buffered events rejected")
	}
	if g.run("voice-user", func() { order <- 4 }) {
		t.Fatal("queue accepted work beyond capacity")
	}
	close(release)
	for want := 1; want <= 3; want++ {
		select {
		case got := <-order:
			if got != want {
				t.Fatalf("out of order: got %d, want %d", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("Gateway queue stalled")
		}
	}
	g.stop()
	if g.run("voice-user", func() {}) {
		t.Fatal("accepted work after shutdown")
	}
}
