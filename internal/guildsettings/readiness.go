package guildsettings

import (
	"context"
	"fmt"

	"github.com/bwmarrin/discordgo"
	"personal-discord-bot/internal/feature"
	"personal-discord-bot/internal/storage"
)

// AssessPage decorates only the displayed groups. Selection and authorization
// always use the original configured switches, never these reports.
func AssessPage(ctx context.Context, r *feature.Registry, s *discordgo.Session, guild string, page []ToggleGroup, refresh bool) {
	var checks []feature.Module
	for i := range page {
		g := &page[i]
		g.Reports = make(map[string]feature.HealthReport)
		if !g.Allowed || !g.Enabled {
			g.Readiness = g.State
			continue
		}
		for _, d := range g.Members {
			if state := g.memberState(d.ID); state != "" && state != "Enabled" && state != "Unknown" {
				g.Reports[d.ID] = normalizeHealth(feature.HealthReport{State: state})
				continue
			}
			m, _ := r.LookupFeature(d.ID)
			if m.Health != nil {
				checks = append(checks, m)
			}
		}
	}
	reports := r.CheckPage(ctx, s, guild, checks, refresh)
	for i := range page {
		g := &page[i]
		if !g.Enabled || !g.Allowed {
			continue
		}
		for _, d := range g.Members {
			if _, ok := g.Reports[d.ID]; !ok {
				g.Reports[d.ID] = normalizeHealth(reports[d.ID])
			}
		}
		g.Readiness = summary(g.Reports)
	}
}

func (g ToggleGroup) memberState(id string) string {
	for _, opt := range logOptions {
		if opt.featureID == id {
			for _, child := range g.OptIns {
				if child.Key == opt.Key {
					return child.State
				}
			}
		}
	}
	return ""
}

func normalizeHealth(report feature.HealthReport) feature.HealthReport {
	switch report.State {
	case "ok", "Ready":
		report.State = "Ready"
	case "warning", "Needs Setup":
		report.State = "Needs Setup"
	case "degraded", "Missing Intent", "Missing Permissions":
		report.State = "Missing Permissions"
	case "Restricted", "Disabled", "Suspended":
	default:
		report.State = "Unknown"
	}
	if report.Detail == "" {
		report.Detail = map[string]string{
			"Ready":               "ตรวจแล้วพร้อมใช้งาน",
			"Needs Setup":         "ตั้งค่าฟีเจอร์ให้ครบ",
			"Missing Permissions": "ตรวจสิทธิ์บอทและ Intent แล้วเริ่มบอทใหม่",
			"Restricted":          "ติดต่อเจ้าของบอท",
			"Disabled":            "ปิดอยู่ เปิดสวิตช์เมื่อต้องการใช้งาน",
			"Suspended":           "เปิดกลุ่มหลักเพื่อใช้งานต่อ",
			"Unknown":             "ยังยืนยันไม่ได้ ลองโหลดใหม่",
		}[report.State]
	}
	return report
}

func summary(reports map[string]feature.HealthReport) string {
	counts := map[string]int{}
	for _, report := range reports {
		counts[report.State]++
	}
	total := len(reports) - counts["Disabled"]
	ready := counts["Ready"]
	state := "Unknown"
	switch {
	case total == 0:
		return "Disabled"
	case ready == total:
		state = "Ready"
	case ready > 0 && ready+counts["Unknown"] < total:
		state = "Partially Ready"
	case counts["Unknown"] == 0:
		for _, cause := range []string{"Missing Permissions", "Needs Setup", "Restricted", "Suspended"} {
			if counts[cause] > counts[state] {
				state = cause
			}
		}
	}
	return fmt.Sprintf("%s %d/%d", state, ready, total)
}

// HealthPage is the feature-only view used by /doctor and the web overview.
// Callers supply the already filtered and paginated catalog.
func HealthPage(ctx context.Context, store *storage.Store, r *feature.Registry, s *discordgo.Session, guild string, modules []feature.Module, refresh bool) map[string]feature.HealthReport {
	reports := make(map[string]feature.HealthReport)
	var checks []feature.Module
	for _, m := range modules {
		if store != nil && m.Group != "" && !m.AlwaysEnabled {
			enabled, err := store.ModuleEnabled(ctx, guild, m.Group)
			if err != nil || !enabled {
				state := "Disabled"
				if err != nil {
					state = "Unknown"
				}
				reports[m.Descriptor.ID] = normalizeHealth(feature.HealthReport{State: state})
				continue
			}
		}
		checks = append(checks, m)
	}
	results := r.CheckPage(ctx, s, guild, checks, refresh)
	for _, m := range checks {
		reports[m.Descriptor.ID] = normalizeHealth(results[m.Descriptor.ID])
	}
	return reports
}
