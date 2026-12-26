# ADR 0001: Feature registry and provider boundaries

## Status

Accepted

## Decision

`internal/feature.Registry` is the runtime catalog and dispatch boundary. Each module has a stable `Descriptor.ID`; command and component dispatch remain registered through `Registry.New`, `Execute`, and `ExecuteComponent`. Module settings and health checks are optional interfaces (`SettingsProvider` and `HealthChecker`) exposed by the descriptor catalog. Admin settings pages list only modules that provide settings. Guild toggles use each module's group key and per-store defaults; existing `guildmodule` keys remain stable.

Feature IDs are durable identifiers. New modules that want a guild toggle must supply an explicit descriptor ID; the registry uses that ID as the default group key when no group is specified. Modules without an explicit ID retain their existing group behavior. `AlwaysEnabled` modules are never presented as toggleable.

## Adding a feature

1. Create a module with a unique `Name` and a stable descriptor ID, user facing name, description, category, and keywords.
2. Add commands, handlers, intents, and lifecycle functions to the module.
3. Set `DefaultEnabled` for a new toggle group. Do not reuse or rename a persisted group key.
4. Optionally implement `SettingsProvider` for admin settings and `HealthChecker` for bounded health reporting.
5. Keep authorization in command definitions and repeat administrator and guild restriction checks in component and modal handlers.
6. Register the module in the generated catalog and cover its public registry or command behavior with tests.

## Compatibility, migration, and rollback

[ADR 0008](0008-ticket-archive-policy.md) permits retiring only the `ticket_transcripts` and `ticket_no_archive` toggle keys in the new baseline, provided their access restrictions are preserved through policy controls.

Guild group identifiers are stored in SQLite. Existing identifiers and their access restrictions must remain intact. New identifiers are installed per `Store` at startup and receive defaults when guild module state is initialized. Changes to storage schema require a migration and a verified database snapshot before migration. Rollback restores the pre-migration snapshot and the prior application version; it must not silently delete newly introduced module rows.

## Verification

Verify registry uniqueness and lookup, settings/provider authorization, dynamic toggle defaults, bulk enable/disable, owner restrictions, paginated last-item reachability, and health checks limited to the requested page. Run the relevant package tests and `go test ./...` before release.

## Limits

`SettingsProvider` and `HealthChecker` implementations own their own I/O limits and must honor the caller context. Registry pagination bounds UI output; it does not make an unbounded provider check safe. The catalog is an in-process snapshot and does not support runtime module hot reload.
