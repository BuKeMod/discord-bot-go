# Feature directory naming

Keep the flat `features/<name>/` layout. Use lowercase directory names accepted by `featurename.Valid` for both scaffolding and discovery. Preserve feature IDs, persisted group keys, and Discord command names when changing paths.

Update imports and run `go generate ./features` in the same change. Check Git's tracked paths for case collisions and verify the generated catalog and Go tests on Windows and Linux.
