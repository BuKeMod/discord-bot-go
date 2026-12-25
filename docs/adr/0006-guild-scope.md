# ADR 0006: Serve every guild that invites the bot

## Status

Accepted.

## Decision

New installations can serve every guild that invites the bot using only `DISCORD_TOKEN`. No guild ID or mode selection is required. Each guild retains its own data, settings, and authorization checks.

Remove single-guild mode and the guild allowlist. Reject configurations containing `DISCORD_GUILD_ID`, `MULTI_GUILD`, or `BOT_ALLOWED_GUILDS` at startup and explain how to remove those keys. Silently ignoring a restriction could expand an existing installation's scope.

Manage per-guild module restrictions in SQLite through an Owner Dashboard. Record changes in an audit history and apply them without restarting the bot. Guild administrators cannot override these restrictions. Preserve existing restrictions when retiring `BOT_DENIED_MODULES` under ADR 0001. Deliver owner controls separately from cleanup.

If `BOT_DENIED_MODULES` is present, stop normal startup and explain how to reconfigure restrictions manually in SQLite before serving guilds. Do not import the variable automatically or maintain two sources of policy. The operator must verify the replacement restrictions before retiring the old setting.

Configure a single optional `BOT_OWNER_ID`. For every Owner Dashboard request, require a valid Discord OAuth session whose user ID matches that configured ID. Guild ownership and administrator permissions confer no bot owner privileges. Without a valid owner ID, deny access to owner controls while allowing the bot to run and continuing to enforce stored restrictions.
