# ADR 0009: Test behavior through production interfaces

## Status

Accepted.

## Decision

After CI passes and a draft release exists, run the [release checklist](../release-checklist.md) manually using the draft artifact, a test bot, and two isolated Discord guilds. Record results and obtain owner approval before publishing. Keep live Discord checks outside CI.

Exercise behavior through the same interfaces as production callers so internal refactors can preserve tests. Drive new behavior with small test-first steps and reproduce bugs with regression tests before fixing them.

Use real SQLite databases in temporary directories for installation, migration, rollback, and concurrency tests. Exercise Discord interactions with a fake transport and dashboard requests with Go's `httptest`. Keep CI independent of live Discord credentials and guilds.

Cover ticket recovery and permissions, atomic module changes and version conflicts, guild settings selection and restrictions, and owner authorization and audit history. Retain race detection, package verification, and deployment smoke tests.

Replace the successful v1.0.0 upgrade rehearsal with fixtures for the ADR 0002 baseline. Test fresh installation, restart without reapplying migrations, and an upgrade preserving existing data using a simulated next migration until a real one exists. Verify whole-batch rollback on failure and rejection of legacy or newer databases without modification.

Test feature removal and compatible reinstallation with data and migration history intact. Verify backup restoration independently and rehearse release rollback with the packaged executable, configuration, and database restored together.

Align draft release instructions with ADR 0002 and ADR 0007. Remove the v1.0.0 in-place upgrade walkthrough and describe the new baseline, incompatible database handling, and explicit data directory selection.

Split CI into independent jobs for formatting, vet and generated-file checks, behavior and integration tests, race detection, and cross-platform checks. Run independent checks in parallel. After these pass, build all six target archives and use the resulting artifacts for migration and deployment checks, including systemd. Require all checks before release. Keep attestation and draft release creation limited to version tags, with publication left to the owner.

Run Go tests, including SQLite integration, data directory, and feature naming checks, on native Linux, Windows, and macOS runners using at least one architecture per OS. On each OS, smoke-test the matching release package after packaging. Linux runs race detection, systemd checks, and cross-compilation for all six OS and architecture pairs. Verify every archive, but do not claim native execution for architectures covered only by cross-compilation.
