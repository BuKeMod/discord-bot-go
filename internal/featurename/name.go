// Package featurename keeps scaffolding and catalog discovery consistent.
package featurename

import (
	"go/token"
	"regexp"
)

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

func Valid(name string) bool {
	return identifier.MatchString(name) && !token.IsKeyword(name) && name != "main"
}
