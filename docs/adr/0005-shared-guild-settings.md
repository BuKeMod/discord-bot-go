# ADR 0005: Share guild module selection across Discord and the dashboard

## Status

Accepted.

## Decision

GuildSettings combines the feature catalog with guild state, restrictions, and toggle versions. It owns search, category filtering, sorting, and selection across all pages. Use the same selection rules for displayed results and bulk action scope under ADR 0004.

Present each toggle group once with a single primary switch, a group name, description, category, and details of its member features. A member name match returns its group. Count the group once for bulk actions even when multiple members match. Preserve separate opt-in controls for member and message logging.

Use the same in-memory substring search on Discord and the dashboard. Normalize whitespace and ignore case. Search group names and keys, feature names and IDs, descriptions, keywords, categories, and slash command names using the available Thai and English text. Show which field or member matched. Use these same matches for bulk selection without fuzzy expansion.

Split a multi-word query on whitespace and match any term (OR). Include a group once if any term matches the group or one of its members. An empty query leaves the other filters unchanged. Apply the same rule to bulk previews and confirmation checks.

Use explicit catalog metadata for shared groups and the feature descriptor for standalone groups. Keep existing group keys stable under ADR 0001. Validate group keys and conflicting definitions at startup so registration order cannot determine group metadata.

Owner-restricted groups remain searchable and filterable by status. Show their name, description, and a generic owner restriction notice without exposing private policy details. Omit toggle controls, exclude them from bulk actions, and enforce restrictions again when processing a change.

Distinguish configured state from effective state. Disabling a parent suspends its child features without clearing their settings. Explain the suspension in both views. On reactivation, resume previously enabled children only when their prerequisites still hold. Never infer a new opt-in from a parent toggle.

Before confirming Enable All, show which previously authorized data collection activities would resume when their parent groups are enabled. Leave disabled opt-ins off and make that clear in the preview. Enable All changes only eligible primary switches.

Use the same bulk preview on Discord and the dashboard. Show the query and filters, total matches, counts of groups changing, already at target, or excluded, and the names of every group that will change. Paginate long lists without narrowing the action. Explain known effects such as stopping active sessions. Revalidate the full eligible scope and versions at confirmation under ADR 0004.

Show readiness separately from the configured switch in both views. Use Ready, Disabled, Needs Setup, Missing Permissions (including missing intents), Restricted, Suspended, or Unknown. Explain the reason and available corrective action. Use existing HealthChecker providers only for the requested page under ADR 0001. Unavailable checks do not change saved settings.

Summarize group readiness with a ready count over enabled members and show member-level reasons. Exclude intentionally disabled members. A disabled parent displays Disabled. Show Ready when all enabled members are confirmed ready, Partially Ready for a mix of ready members and confirmed problems, and the main cause when all enabled members have confirmed problems. Identify unknown results explicitly and never count them as ready.

Search and filter across pages using only catalog and settings data. After pagination, check readiness only for the displayed groups, with bounded concurrency and timeouts. Share an in-memory cache across Discord and the dashboard for 30 seconds per guild and feature. Invalidate affected entries on settings changes and allow explicit refresh. Never use cached readiness to authorize an action or determine bulk membership.

Discord and the web dashboard retain user authorization, rendering, and page size choices. This keeps presentation constraints out of GuildSettings and lets both channels test selection through the same interface.
