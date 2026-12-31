# 7. Protect recorded results with versioned digests and a chain

Date: 2026-12-31

## Status

Accepted

## Context

Recorded results must never be changed or deleted. Intake currently computes
a digest before PostgreSQL assigns the result ID and creation time, using the
JSON form of the public Go model. It does not verify that digest on read.
The normal startup passes an empty `HASH_KEY` as a configured key, so an
installation without a secret produces HMAC with an empty key rather than
plain SHA-256. Samples do not yet have digests.

A digest of each row can detect a changed row, but cannot reveal that a whole
row was removed. A chain can reveal missing or reordered rows as long as its
head remains trustworthy. Neither approach proves that an administrator
could not alter the database. The product needs configurable strengths and an
honest account of what each one can establish.

The accepted sample-voiding policy updates the sample record and leaves its
results unchanged. Sample voids are not separate history events. Restoring an
older sample row together with its older digest can therefore reverse a void
without detection; this limitation is accepted.

## Decision

### Protection levels

Deployments may add these protections cumulatively:

| Level | Mechanism | Limit |
| --- | --- | --- |
| Hard to change | Intake's database account cannot update or delete committed results | A database administrator can |
| Tamper-evident | Verified SHA-256 row digests and one installation-wide result chain | Someone able to rewrite the database can recompute the chain |
| Tamper-resistant | HMAC-SHA-256 with a secret outside the database | A stolen key permits forgery; the latest rows can still be removed with the head |
| Externally provable | Periodic chain-head checkpoints in independently controlled storage | Changes after the most recent checkpoint remain unanchored |

Intake reports the configured level and must not call any level absolutely
irrefutable. The checkpoint level is optional and may be implemented later.

### Versioned digest format

Intake uses a dedicated, immutable encoder for each payload version, never
the public result or sample model. Version 1 uses UTF-8 JSON objects with
fixed field names and order, no insignificant whitespace, and explicit
`null` for absent optional values. Modifiers are sorted and deduplicated.
Finite binary64 values use a round-tripping JSON number; negative zero is
normalized to zero. IDs use lowercase canonical text. Times use UTC with
microsecond precision and a fixed six-digit fractional part. Golden byte
fixtures define the encoding across code changes. A changed field set or
encoding requires a new version, not a reinterpretation of version 1.

The result v1 payload contains, in this order: format version, algorithm,
key ID, chain epoch, sequence, previous digest, result ID, serial number,
part number, canonical test name, modifiers, numeric result, unit, decimal
places, minimum and maximum values, submitting user, submission ID,
creation time, update time, and the existing legacy void fields. New
result-entry fields such as source inputs and comments require a new payload
version. New results have null legacy void fields; those columns must not be
used to change a committed result. The legacy fields cannot be dropped while
version 1 verification still needs their stored values.

The sample v1 payload contains, in this order: format version, algorithm,
key ID, sample ID, serial number, part number, status, creation time, update
time, and void actor, time, reason, and comment. It is computed at
registration and at every status change.

The digest input is `qme:result:v1\n` or `qme:sample:v1\n`, followed by
the canonical JSON bytes. The stored digest is lowercase hexadecimal.
With no nonempty active key, the algorithm is plain SHA-256 and key ID is
null. With an active key, it is HMAC-SHA-256 and key ID names that key.
The algorithm, key ID, and format version are stored with each record so
verification never guesses which method was used. An empty key is not a
keyed mode.

Result identity and timestamps must be fixed before hashing and persisted
unchanged in the same transaction as the digest. A write cannot commit an
unhashed result. The implementation may explicitly assign a UUIDv7 and
microsecond UTC timestamps before insertion.

### Result chain and verification

One chain covers all recorded results in an installation. A transactional
chain head assigns a contiguous sequence and previous digest while the
result is saved. The head and insert commit together, serializing result
inserts. A new result's digest covers its sequence and predecessor. Samples
have independent digests and do not enter the result chain.

Intake verifies a result or sample digest whenever it reads that record.
Result reads also check available neighboring links. Before appending,
Intake verifies the current head against the latest result. A full chain
scan runs at startup before Intake accepts results and at least every
24 hours thereafter. Operational settings may increase scan frequency.
Read checks alone cannot find damage to never-read rows. A database-only
scan cannot detect removal of the newest rows together with a matching
rollback of the chain head; external checkpoints address that gap.

Every failure remains visible to Quality Managers. The response policy is
configurable as warn, quarantine, or halt. The default quarantines known
affected samples and excludes their suspect results from normal use. An
unattributable gap, including a missing chain row whose sample is unknown,
halts new result intake by default. A policy cannot suppress verification
or silently repair a digest. Recovery either restores authentic rows from
an independent copy or records an explicit Quality Manager incident and
starts a new chain epoch. The broken history remains available for audit;
it is never silently recomputed.

### Existing results and keys

Current digests are legacy version 0. Their field coverage and algorithm
must be identified before migration. Intake checks each legacy digest using
the key actually used for it, including the historical empty-key behavior
where applicable. An unknown key or mismatch requires investigation and
an explicit incident decision; migration cannot silently bless it.
An explicitly dated version 1 baseline is built from existing rows in
creation-time and ID order. That baseline attests to their state at
migration, not to their earlier history.

An installation has one active HMAC key ID and may retain older
verification keys. Keys come from environment-appropriate secret
management, never from the result database. Rotation changes the active
ID for new digests while old keys remain available for old records.
Missing historical keys make those records unverifiable; they are not
automatically rehashed. A switch between unkeyed and keyed mode is
recorded per result and sample using its algorithm and key ID.

Optional external checkpoints contain chain epoch, sequence, digest, and
time. They must be stored outside the database under separate control.
Their destination and cadence are deployment decisions.

## Consequences

The chain adds contention to result inserts and requires a full-history
verification path. Startup verification may delay readiness for large
installations; the implementation must expose progress and bound operational
impact without skipping checks. Administrators must retain historical
verification keys and a trustworthy recovery copy.

Implementation requires new Intake schema objects and migration of
existing rows. The schema change needs approval before any migration is
written. The design does not claim that a digest proves who entered a
result or that an uncheckpointed chain prevents a database administrator
from removing its tail. Sample void rollback remains an accepted limit.
