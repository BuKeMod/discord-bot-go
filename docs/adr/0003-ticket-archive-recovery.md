# ADR 0003: Recover ticket archives independently of Admin Log delivery

## Status

Accepted.

## Decision

Keep Archive Checkpoint rules and persistence within the ticket feature. Closing, recovery, and archived-room deletion share a completeness check. Conflicting records block automatic closure and deletion. Keep the room, log a warning, and request administrator review. Completeness alone never authorizes deletion. Retain the separate permission, transcript freshness, and deletion confirmation checks.

Resume valid partial deliveries using receipts for the same ticket, destination, transcript revision, and part. Reconcile uncertain sends against Discord before retrying. Stop if delivery cannot be verified. A destination change requires administrator confirmation and a complete archive at the new destination. Preserve existing files and never credit receipts from a different destination.

For a rebuild, recheck administrator rights, destination access, and the current ticket and checkpoint before starting. Reject stale or concurrent requests. Confirmation is single-use, bound to the initiating administrator, and expires five minutes after review starts or on restart. Persist progress after each successful part so interrupted work can resume.

## Admin Log

Record incidents in the system log. Send a minimal alert without transcript content only to a verified private Admin Log for the guild. Default to administrators only. Explicitly designated staff roles may read alerts but cannot authorize recovery or change settings through that role. Fall back to the system log if the audience cannot be verified.

Track one alert per incident across restarts using its stored Discord message ID. Update the notice as recovery progresses and disable its action on resolution. Replace a confirmed deleted notice only after rechecking access.

## Consequences

Ticket state is authoritative. A failed alert update can leave Discord showing an old status. Persist pending notification work, retry it a bounded number of times, and reconcile pending updates on startup. Notification retries must never rerun recovery, resend transcript files, or undo a successful close. Recheck current ticket state on every action, including clicks on stale alerts.
