# 7. Protect recorded results with versioned digests and a chain

Date: 2026-12-31

## Status

Accepted

## Context

Recorded results must never be changed or deleted. Intake currently stores a
digest for each result but does not verify it. The digest omits the
database-assigned identity and time, and a digest for each row cannot reveal
that a row has been removed.

Clients need different levels of assurance. A database administrator can
still alter local data, so the system must describe the strength and limits
of its protections accurately.

## Decision

Each result and sample has a digest over a fixed, versioned representation
of its meaningful stored fields. Result coverage includes identity, value,
interpretation context, actor, and time. Sample coverage includes identity,
product, status, and void details. Intake verifies digests when records are
read. With no key, it uses SHA-256; with a key kept outside the database, it
uses HMAC-SHA-256. The record identifies its format and key so older records
remain verifiable after rotation.

Recorded results also form one installation-wide hash chain. Intake appends
each result digest and advances the chain head atomically. Each link commits
to the previous link and the result digest. Intake verifies the chain on
read and through periodic full-history checks. The chain makes missing or
reordered results detectable while its head remains trustworthy. Samples
have independent digests and do not join the result chain.

Integrity failures stay visible and are never silently repaired. A
deployment can choose a warn, quarantine, or halt response. By default,
Intake quarantines samples known to be affected and halts new result intake
when a gap cannot be attributed to a sample. Recovery must preserve evidence
of the break and require an explicit decision by a Quality Manager.

Protection can be strengthened in stages: restrict Intake's database write
privileges, verify unkeyed digests and the chain, use a secret HMAC key, and
optionally retain chain-head checkpoints under independent control.
Checkpoints can reveal a rollback of the newest results and chain head.
Each stage has limits; none makes a result absolutely irrefutable.

Existing results become an explicitly dated baseline. Migration must check
their legacy digests where possible and must not claim to prove their state
before that baseline. Unknown keys and mismatches require an explicit
incident decision rather than silent rehashing.

Sample voiding updates the sample and its digest while leaving recorded
results unchanged. Restoring an older sample row together with its digest
can reverse a void without detection. This is an accepted limit of the
sample-voiding policy.

## Consequences

Result inserts serialize at the chain head, and verification requires
full-history scans and custody of historical keys. External checkpoints
need an independently controlled destination to add meaningful assurance.

The exact payload fields and encoding, schema, migration steps, scan
schedule, key supply interface, and recovery workflow belong to the
implementation stories and code. Schema changes require approval before
migrations are edited.
