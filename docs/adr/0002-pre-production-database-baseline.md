# ADR 0002: Establish a new pre-production database baseline

## Status

Accepted.

## Decision

The bot has no production deployments yet. Consolidate the pre-production SQLite schema into one project baseline for fresh installations and append ordered migrations from that baseline. We accept losing automatic upgrades from earlier development databases to avoid maintaining obsolete upgrade paths across the project.

The baseline comprises core migrations in storage and feature-owned migrations alongside each feature. A single runner in storage coordinates execution order, transactions, and backups. Features own their schema changes without duplicating migration logic.

Keep one SQLite database and a shared `schema_migrations` table. Record each applied migration once per (module, version), with core and each feature maintaining independent version sequences. This lets features evolve without coordinating a global migration number. Reserve `PRAGMA user_version` for the baseline generation.

At startup, apply pending migrations for core and every installed feature before serving requests. Guilds share the database and can enable different features, so guild toggles never determine which migrations run. Enabling a feature requires no schema changes at runtime.

Run the entire pending batch in one SQLite transaction, including all writes to `schema_migrations`. Every migration must support that transaction. On failure, roll back the whole batch and stop startup so the database cannot be left partially upgraded.

Apply core first, then features in stable feature ID order, with versions ascending within each owner. Features may reference core tables and own their own tables. Avoid foreign keys across features so that migration correctness does not depend on the relative order of unrelated features.

When a feature is absent from the installed catalog, warn and continue startup. Preserve its tables, data, and migration history so a compatible version can resume using them if reinstalled. Permanent removal requires an explicit cleanup migration. A guild disabling a feature does not count as removal.

Before applying any migration, compare the recorded versions of core and all installed features, including reinstalled features, with the versions supported by the running code. If any recorded version is newer, stop startup without modifying the database and report the owner and both versions. Upgrade the bot or restore a compatible application and verified snapshot together. Never downgrade the schema automatically.

## Consequences

Use a baseline identifier separate from the migration version. If an existing database contains an incompatible schema, stop startup without changing its data and explain how to inspect, back up, or reset it. Reset requires explicit operator confirmation and a verified backup before any destructive step.

This is a one-time compatibility break. ADR 0001 still governs registry identifiers, access restrictions, verified snapshots before migrations of existing databases, and rollback.
