# Issue tracker

Issues and specs for `BuKeMod/discord-bot-go` live in GitHub Issues. Use the `gh` CLI.

- Publish an issue or spec with `gh issue create`. Use `--body-file` for multiline text.
- Fetch a ticket with `gh issue view <number> --comments`. Include labels when triaging.
- Find open tickets with `gh issue list` and filter by label or state as needed.
- Use `gh issue comment`, `gh issue edit`, and `gh issue close` to post comments, manage labels, and close tickets.
- Use `git remote -v` to identify the repository, or pass `--repo BuKeMod/discord-bot-go` explicitly.

**PRs as a request surface: no.**

## Wayfinder

Use a GitHub issue labelled `wayfinder:map` for the map. Link tickets as sub-issues and label them `wayfinder:research`, `wayfinder:prototype`, `wayfinder:grilling`, or `wayfinder:task`.

Use GitHub issue dependencies to record blockers. If sub-issues or dependencies are unavailable, record the links in the map and use a `Blocked by:` line on each blocked ticket.

Claim the first open, unblocked, unassigned ticket in map order by assigning it to yourself. To resolve it, post the outcome, close the ticket, and add a summary with a link to the map.
