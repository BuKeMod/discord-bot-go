# Discord Bot

The bot helps administrators manage Discord servers and support tickets.

## Language

**Archive Checkpoint**:
A record of how much of a specific version of a ticket transcript has been delivered to its archive destination. The checkpoint can represent partial or complete delivery.
_Avoid_: Archive confirmation, ticket closure

**Complete Ticket Archive**:
A ticket transcript whose delivery to the archive destination is confirmed for every part. Conflicting delivery records leave completion unconfirmed.
_Avoid_: Closed ticket

**Archive Delivery Receipt**:
Evidence that a specific part of a ticket transcript was delivered to a particular destination. It confirms past delivery, but does not guarantee that the file is still available there.

**Archive Destination**:
The private channel or direct conversation designated to receive the complete ticket transcript. An optional copy sent to the ticket owner does not count toward delivery to the archive destination.

**Ticket Archive Policy**:
A guild's single choice for closing tickets. It requires delivery to a private channel or the ticket owner's direct messages, or allows deletion without an archive after explicit confirmation. An unconfigured policy blocks closure.

**Admin Log**:
A guild's shared private channel for alerts that require administrator attention across features. Only administrators may read it by default, but they can designate staff roles for read access.

**Admin Log Staff Role**:
A guild role designated to read Admin Log alerts. This role alone grants no authority to confirm ticket recovery or change settings.

**Ticket Recovery Alert**:
An Admin Log notice for one ticket recovery incident. The same notice tracks the incident from the request for administrator action through recovery and resolution, even across bot restarts.

**Module Toggle**:
A guild setting that enables or disables a group of features together. Features that are always enabled are excluded from both individual and bulk toggles.

**Toggle Group**:
The features controlled by one primary Module Toggle in a guild. Individual features may also require separate opt-in before they can run.

**Configured State**:
The on or off setting for a feature or group in a guild. Turning off a parent group preserves the configured state of its child features.

**Effective State**:
Whether a feature can run in a guild given its configured state, parent group, permissions, and other prerequisites. A configured feature can be temporarily inactive.

**Readiness**:
The current assessment of whether a feature can run in a guild and what, if anything, prevents it from running. Unknown means there is insufficient information to make that assessment.

**Partially Ready**:
A toggle group in which at least one enabled feature is ready and at least one other enabled feature has a confirmed problem. Intentionally disabled features do not count as problems.

**Bot Owner**:
The person authorized to restrict module availability across guilds. Owning or administering a guild does not grant this authority.
