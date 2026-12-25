package logs_config

import "testing"

func TestLogSettingsExcludeTicketDestination(t *testing.T) {
	for _, k := range logKinds {
		if k == "ticket" {
			t.Fatal("ticket transcript destination must use ticket settings")
		}
	}
}
