# ADR 0007: Use one explicit desktop data directory

## Status

Accepted.

## Decision

Desktop installations use the operating system's standard per-user application data directory unless the operator supplies `--data-dir`. Remove legacy directory discovery and import prompts so startup has one predictable data location. Leave configuration and databases outside the selected directory untouched by this change.
