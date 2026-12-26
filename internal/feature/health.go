package feature

import (
	"context"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
)

type healthKey struct{ guild, id string }
type healthEntry struct {
	group   string
	report  HealthReport
	expires time.Time
}
type healthCache struct {
	mu      sync.Mutex
	slots   chan struct{}
	entries map[healthKey]*healthEntry
}

// InvalidateHealth drops a group's display-only results, including pending
// writes. An empty group denotes a bulk edit.
func (r *Registry) InvalidateHealth(guild, group string) {
	if r == nil {
		return
	}
	c := &r.health
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, v := range c.entries {
		if k.guild == guild && (group == "" || v.group == group) {
			delete(c.entries, k)
		}
	}
}

func (r *Registry) checkHealth(ctx context.Context, s *discordgo.Session, guild string, m Module, refresh bool) HealthReport {
	c := &r.health
	key := healthKey{guild, m.Descriptor.ID}
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[healthKey]*healthEntry)
	}
	now := time.Now()
	if e := c.entries[key]; !refresh && e != nil && now.Before(e.expires) {
		c.mu.Unlock()
		return e.report
	}
	for k, e := range c.entries {
		if !e.expires.IsZero() && !now.Before(e.expires) {
			delete(c.entries, k)
		}
	}
	e := &healthEntry{group: m.Group}
	c.entries[key] = e
	c.mu.Unlock()
	result := m.Health.Check(ctx, s, guild)
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() != nil {
		if c.entries[key] == e {
			delete(c.entries, key)
		}
		return HealthReport{}
	}
	e.report = result
	e.expires = time.Now().Add(30 * time.Second)
	return result
}

// CheckPage bounds work across concurrent Discord and dashboard requests.
// A provider ignoring cancellation retains its slot until it actually exits.
func (r *Registry) CheckPage(ctx context.Context, s *discordgo.Session, guild string, modules []Module, refresh bool) map[string]HealthReport {
	reports := make(map[string]HealthReport)
	if len(modules) == 0 || ctx.Err() != nil {
		return reports
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	r.health.mu.Lock()
	if !refresh {
		now := time.Now()
		misses := make([]Module, 0, len(modules))
		for _, m := range modules {
			id := m.Descriptor.ID
			entry := r.health.entries[healthKey{guild, id}]
			if entry != nil && now.Before(entry.expires) {
				reports[id] = entry.report
			} else {
				misses = append(misses, m)
			}
		}
		modules = misses
	}
	if r.health.slots == nil {
		r.health.slots = make(chan struct{}, 4)
	}
	slots := r.health.slots
	r.health.mu.Unlock()
	type result struct {
		id     string
		report HealthReport
	}
	done := make(chan result, len(modules))
	pending := 0
	for len(modules) > 0 || pending > 0 {
		var acquire chan struct{}
		if len(modules) > 0 {
			acquire = slots
		}
		select {
		case <-ctx.Done():
			return reports
		case out := <-done:
			reports[out.id] = out.report
			pending--
		case acquire <- struct{}{}:
			m := modules[0]
			modules = modules[1:]
			pending++
			go func() {
				defer func() { <-slots }()
				var report HealthReport
				if ctx.Err() == nil && m.Health != nil {
					report = r.checkHealth(ctx, s, guild, m, refresh)
				}
				done <- result{m.Descriptor.ID, report}
			}()
		}
	}
	return reports
}
