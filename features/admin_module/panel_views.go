package admin_module

import (
	"encoding/json"
	"sync"
	"time"
)

type panelView struct {
	guild   string
	filter  panelFilter
	expires time.Time
}

type panelViews struct {
	mu    sync.Mutex
	views map[string]panelView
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
