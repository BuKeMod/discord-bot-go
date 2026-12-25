# Feature directory naming

Keep the flat `features/<name>/` layout. Use lowercase directory names accepted by `featurename.Valid` for both scaffolding and discovery. Preserve feature IDs, persisted group keys, and Discord command names when changing paths.

Update imports and run `go generate ./features` in the same change. Check Git's tracked paths for case collisions and verify the generated catalog and Go tests on Windows and Linux.

For a feature that owns tables, put its migration SQL in `features/<name>/schema`. Export the stable descriptor ID as `ID` and an append-only sequence from `Steps() []string`. Do not import the parent feature or storage from this package. The generator discovers it alongside `feature.go` and updates `internal/storage/catalog_generated.go`. Confirm both catalogs with `go run ./cmd/featuregen -check`. Storage runs these steps before feature startup, including for disabled groups.
