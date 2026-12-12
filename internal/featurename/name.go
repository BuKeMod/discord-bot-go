// Package featurename keeps scaffolding and catalog discovery consistent.
package featurename

import (
	"go/token"
	"regexp"
	"slices"
)

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

func Valid(name string) bool {
	return identifier.MatchString(name) && !token.IsKeyword(name) && name != "main"
}

// Existing import paths predate the lowercase package convention.
var legacy = []string{
	"Admin_module",
	"Admin_status",
	"Fun_choose",
	"Fun_coinflip",
	"Fun_roll",
	"Logs_config",
	"Logs_member",
	"Logs_message",
	"Logs_mod",
	"Mod_actions",
	"Utility_avatar",
	"Utility_party",
	"Utility_poll",
	"Utility_remind",
	"Utility_roleinfo",
	"Utility_serverinfo",
	"Utility_ticket",
	"Utility_timestamp",
	"Utility_userinfo",
	"Voice_activity",
	"Voice_log",
}

func Discoverable(name string) bool { return Valid(name) || slices.Contains(legacy, name) }
