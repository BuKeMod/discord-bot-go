# ADR 0004: Notify the registry only for committed module disables

## Status

Accepted.

## Decision

GuildSettings coordinates individual and bulk module changes for Discord and the web dashboard. Each entry point retains user authorization checks. Preserve owner restrictions, stable group keys, and always-enabled features as required by ADR 0001.

Determine which eligible groups actually change and persist those changes in one transaction. After a successful commit, notify the registry once per group that changed from enabled to disabled. A repeated disable, an enable, or a failed transaction produces no stop notification.

Use optimistic concurrency checks for Discord and the web dashboard. After authorization, compare the requested state and the state the administrator saw with the current state in the same transaction as the write. If the requested state already holds, succeed without side effects. If the view is stale and the change is still needed, reject the conflicting change and offer a refresh.

Track a settings version per guild and stable toggle group key, independent of schema migration versions. Features sharing a toggle share its version. Increment it in the same transaction only when the state changes. For a required change, compare the version from the administrator's view with the stored version to detect intervening changes even when the state has returned to its original value.

Enable All and Disable All are atomic. Ignore version differences for eligible groups already in the requested state. If any group requiring a change has a stale version, abort the entire batch without changing any state or version and without notifying the registry. Show refreshed information and require a new confirmation.

Discord and the web dashboard apply bulk actions to distinct toggle groups matching the current search and filters across all pages. With no filters, the scope is the whole guild. Show the active filters and count the groups that would change before confirmation. Retain owner restrictions, always-enabled exclusions, and separate opt-in requirements.

At confirmation, recompute the eligible group keys for the same action and filters. Compare the full set with the preview, including groups already in the requested state. If membership changed, cancel the batch and request fresh confirmation even if the count is unchanged.

Serialize individual and bulk changes per guild within one process, from validation through completion of synchronous registry notifications. Commit the database transaction before calling the registry. Other guilds do not share this application lock. Revisit this design if multiple processes can control the same guild.

Before releasing the guild lock, stop admitting sessions for the disabled group and detach its active sessions. Voice Activity captures uncounted time at that cutoff and takes ownership of pending writes. Persist and retry those totals outside the guild lock, keeping the captured time separate from any sessions started after re-enabling. GuildSettings does not manage feature-specific retries.

## Consequences

Disable All can no longer broadcast a stop to every toggleable group. A repeated disable also cannot repair a missed notification by itself.

Voice Activity statistics retain the existing 15-second checkpoint interval, in-memory pending writes, retries, and best-effort flush on orderly shutdown. We accept losing unpersisted time on a crash to avoid a durable queue for usage statistics. The interval is not a loss limit: failed writes can accumulate across multiple checkpoints.
