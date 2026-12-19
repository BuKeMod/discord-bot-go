package main

import (
	"hash/fnv"
	"log/slog"
	"sync"
	"sync/atomic"
)

// Each key is handled in arrival order. Synchronous Gateway callbacks only
// enqueue work so a slow REST call cannot stall the Gateway reader.
type gate struct {
	mu      sync.Mutex
	done    chan struct{}
	queues  []chan func()
	wg      sync.WaitGroup
	closing bool
	dropped atomic.Uint64
	name    string
}

func newGate(name string, workers, capacity int) *gate {
	g := &gate{name: name, done: make(chan struct{}), queues: make([]chan func(), workers)}
	for i := range g.queues {
		queue := make(chan func(), capacity)
		g.queues[i] = queue
		g.wg.Go(func() {
			for {
				select {
				case <-g.done:
					return
				case fn := <-queue:
					select {
					case <-g.done:
						return
					default:
						fn()
					}
				}
			}
		})
	}
	return g
}

func (g *gate) run(key string, fn func()) bool {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(key))
	queue := g.queues[hash.Sum32()%uint32(len(g.queues))]
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closing {
		return false
	}
	select {
	case queue <- fn:
		return true
	default:
		dropped := g.dropped.Add(1)
		if dropped&(dropped-1) == 0 {
			slog.Warn("gateway work queue full", "queue", g.name, "dropped", dropped)
		}
		return false
	}
}

func (g *gate) stop() {
	g.mu.Lock()
	if !g.closing {
		g.closing = true
		close(g.done)
	}
	g.mu.Unlock()
	g.wg.Wait()
}
