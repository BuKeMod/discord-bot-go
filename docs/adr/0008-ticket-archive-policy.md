# ADR 0008: Use one ticket archive policy per guild

## Status

Accepted.

## Decision

Replace the two independently stored mode flags with one policy in the new database baseline. The wizard, readiness checks, and close workflow share four mutually exclusive states: `unconfigured` blocks closure, `channel` requires a private archive channel, `dm` delivers to the ticket owner, and `no_archive` requires fresh explicit confirmation before deletion. An optional owner copy is separate from the primary destination. Remove the legacy DM fallback.

This changes how the guild records its choice. It must not silently grant permission, bypass owner restrictions under ADR 0001, or allow failed archive recovery to fall back to deletion.

Keep `tickets` as the primary module toggle. The bot owner independently permits or restricts channel archiving, DM archiving, and closure without archiving per guild. Guild administrators choose among permitted policies. GuildSettings checks eligibility when saving and before closure. If the selected policy becomes restricted, retain the saved choice and block closure until a permitted policy is in effect. Never switch modes automatically.

The owner restriction on DM delivery covers both primary archives and optional owner copies. Recheck it before sending any transcript part by DM. When restricted, block primary DM archiving and suppress optional DM copies without clearing the saved copy preference. Show the restriction in settings. Permitted channel archiving can still complete independently.

New guilds permit all three modes by default but start with the policy set to `unconfigured` and optional owner copies off. A guild administrator must explicitly select a permitted mode before closure. Permission alone never triggers archiving or deletion. Every deletion without an archive requires fresh confirmation.

## Exception to ADR 0001

Retire only the `ticket_transcripts` and `ticket_no_archive` toggle keys in the new baseline. Replace their access controls with policy restrictions. Before serving an existing guild, verify that the replacement rules preserve all previous denials. Other persisted group keys remain unchanged.
