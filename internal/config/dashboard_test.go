package config

import "testing"

func TestDashboardCredentialsParseFromFileValues(t *testing.T) {
	c, err := parseFileValues(map[string]string{"DISCORD_TOKEN": "bot-token", "DASHBOARD_CLIENT_ID": "123456789012345678", "DASHBOARD_CLIENT_SECRET": "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if c.DashboardClientID != "123456789012345678" || c.DashboardClientSecret != "secret" {
		t.Fatal("dashboard credentials not loaded")
	}
	if warnings := fileWarnings(map[string]string{"DASHBOARD_CLIENT_ID": "x", "DASHBOARD_CLIENT_SECRET": "y"}); len(warnings) != 0 {
		t.Fatalf("warnings %v", warnings)
	}
}
