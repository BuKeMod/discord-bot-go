# Feature directory naming

## Phase 4 migration plan

Keep the flat `features/<name>/` layout. Rename the 21 mixed-case directories listed in `internal/featurename/name.go` to lowercase in a dedicated change. Update imports and generated catalog paths together. Preserve feature IDs, persisted group keys, and Discord command names.

Use the same lowercase validation for scaffolding and discovery. Remove the legacy name exceptions and retain checks for path collisions across operating systems. Verify the tracked paths, generated catalog, and Go tests on Windows and Linux.
