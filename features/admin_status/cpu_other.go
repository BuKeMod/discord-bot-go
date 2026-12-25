//go:build !windows && !linux && !darwin && !dragonfly && !freebsd && !netbsd && !openbsd

package admin_status

import "time"

func processCPUTime() (time.Duration, bool) {
	return 0, false
}
