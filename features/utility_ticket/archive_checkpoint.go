package utility_ticket

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
)

var errArchiveConflict = errors.New("archive checkpoint conflict requires administrator review")
var errLegacyArchiveRevision = errors.New("legacy archive revision cannot confirm delivery")

type archiveCheckpoint struct {
	digest, destination, latest, closer, reason string
	sent, parts                                 int
	archived                                    bool
}

func (h *handler) archiveCheckpoint(ctx context.Context, channel string) (archiveCheckpoint, error) {
	var c archiveCheckpoint
	err := h.Store.SQL().QueryRowContext(ctx, `SELECT digest,destination,latest_id,closer,reason,sent,parts,archived
		FROM ticket_archives WHERE channel_id=?`, channel).Scan(&c.digest, &c.destination, &c.latest, &c.closer, &c.reason, &c.sent, &c.parts, &c.archived)
	if errors.Is(err, sql.ErrNoRows) {
		return archiveCheckpoint{}, nil
	}
	if err != nil {
		return archiveCheckpoint{}, errors.New("read archive checkpoint")
	}
	if !c.valid() {
		if c.consistentCounts() && c.digest != "" && !strings.HasPrefix(c.digest, "v2:") {
			return c, errLegacyArchiveRevision
		}
		return archiveCheckpoint{}, errArchiveConflict
	}
	return c, nil
}

// archiveCheckpointSnapshot preserves even inconsistent rows for stale-confirmation checks.
func (h *handler) archiveCheckpointSnapshot(ctx context.Context, channel string) (archiveCheckpoint, error) {
	var c archiveCheckpoint
	err := h.Store.SQL().QueryRowContext(ctx, `SELECT digest,destination,latest_id,closer,reason,sent,parts,archived FROM ticket_archives WHERE channel_id=?`, channel).Scan(&c.digest, &c.destination, &c.latest, &c.closer, &c.reason, &c.sent, &c.parts, &c.archived)
	if errors.Is(err, sql.ErrNoRows) {
		return archiveCheckpoint{}, nil
	}
	if err != nil {
		return archiveCheckpoint{}, errors.New("read archive checkpoint snapshot")
	}
	return c, nil
}

func (c archiveCheckpoint) consistentCounts() bool {
	return c.parts > 0 && c.sent >= 0 && c.sent <= c.parts && c.archived == (c.sent == c.parts) && c.destination != ""
}

func (c archiveCheckpoint) valid() bool {
	if !c.consistentCounts() {
		return false
	}
	if c.archived {
		return currentArchiveDigest(c.digest)
	}
	revision, fingerprint, ok := strings.Cut(c.digest, ":partial:")
	return ok && currentArchiveDigest(revision) && digestHex(fingerprint)
}

func (c archiveCheckpoint) completeFor(revision, latest, destination string) bool {
	return c.archived && c.valid() && c.digest == revision && c.latest == latest && c.destination == destination
}

func currentArchiveDigest(digest string) bool {
	hash, ok := strings.CutPrefix(digest, "v2:")
	return ok && digestHex(hash)
}

func digestHex(text string) bool {
	if len(text) != 64 {
		return false
	}
	_, err := hex.DecodeString(text)
	return err == nil
}
