package admin_module

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"personal-discord-bot/internal/guildsettings"
)

type panelView struct {
	guild   string
	filter  panelFilter
	expires time.Time
}

type panelViews struct {
	mu    sync.Mutex
	views map[string]panelView
	bulk  map[string]bulkView
}

type bulkView struct {
	guild, actor string
	filter       guildsettings.ModuleFilter
	preview      guildsettings.BulkPreview
	target       bool
	expires      time.Time
}

func (p *panelViews) rememberBulk(guild, actor string, filter panelFilter, preview guildsettings.BulkPreview, target bool) string {
	data, _ := json.Marshal(struct {
		Guild, Actor string
		Filter       panelFilter
		Target       bool
	}{guild, actor, filter, target})
	id := componentTag(fmt.Sprintf("%s:%d:%s", data, time.Now().UnixNano(), strings.Join(preview.Candidates, ",")))[:16]
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.bulk == nil {
		p.bulk = make(map[string]bulkView)
	}
	now := time.Now()
	for key, view := range p.bulk {
		if !now.Before(view.expires) {
			delete(p.bulk, key)
		}
	}
	const maxBulkViews = 256
	if len(p.bulk) >= maxBulkViews {
		var oldestID string
		var oldest time.Time
		for key, view := range p.bulk {
			if oldest.IsZero() || view.expires.Before(oldest) {
				oldestID, oldest = key, view.expires
			}
		}
		delete(p.bulk, oldestID)
	}
	p.bulk[id] = bulkView{guild: guild, actor: actor, filter: guildsettings.ModuleFilter{Search: filter.Search, Category: filter.Category, Status: filter.Status}, preview: preview, target: target, expires: now.Add(10 * time.Minute)}
	return id
}

func (p *panelViews) getBulk(guild, actor, id string) (bulkView, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	view, ok := p.bulk[id]
	if !ok || view.guild != guild || view.actor != actor {
		return bulkView{}, false
	}
	if !time.Now().Before(view.expires) {
		delete(p.bulk, id)
		return bulkView{}, false
	}
	return view, true
}

func (p *panelViews) remember(guild string, filter panelFilter) string {
	if filter.Search == "" && filter.Category == "" && filter.Status == "" && filter.Page == 0 {
		return ""
	}
	data, _ := json.Marshal(filter)
	id := componentTag(guild + ":" + string(data))[:16]
	filter.Session, filter.Registry, filter.Refresh, filter.ViewID = nil, nil, false, id
	now := time.Now()

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.views == nil {
		p.views = make(map[string]panelView)
	}
	const maxViews = 1024
	if len(p.views) >= maxViews {
		var oldestID string
		var oldest time.Time
		for id, view := range p.views {
			if !now.Before(view.expires) {
				delete(p.views, id)
				continue
			}
			if oldest.IsZero() || view.expires.Before(oldest) {
				oldestID, oldest = id, view.expires
			}
		}
		if len(p.views) >= maxViews {
			delete(p.views, oldestID)
		}
	}
	p.views[id] = panelView{guild: guild, filter: filter, expires: now.Add(10 * time.Minute)}
	return id
}

func (p *panelViews) get(guild, id string) (panelFilter, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	view, ok := p.views[id]
	if !ok || view.guild != guild {
		return panelFilter{}, false
	}
	if !time.Now().Before(view.expires) {
		delete(p.views, id)
		return panelFilter{}, false
	}
	return view.filter, true
}
