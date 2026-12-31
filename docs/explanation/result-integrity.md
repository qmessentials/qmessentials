# Result integrity

Irrefutability of recorded results is central to QMEssentials' purpose.
This page explains how strong that guarantee can be
and what it costs to strengthen it.

**Status: under discussion.**
Only the points under [Settled](#settled) are decided.
The rest is a proposal to return to after the current story design work,
and none of it describes an implemented capability
unless [Today](#today) says so.

## Settled

- A second accepted result for the same reading must always fail.
  A reading is identified by sample, test, and modifiers,
  so a different modifier signifies a different reading.
- The strength of the guarantee is configurable.
  A client may want results to be hard to change, or tamper-evident,
  rather than irrefutable.
  An HMAC key is therefore optional.
- A full blockchain is not wanted.
- Voiding updates the sample record, which carries its own digest.
  Test results are not changed, and there are no separate void events.
- Accepted limit: someone with database access
  who restores a sample's earlier values together with its earlier digest
  can reverse a void undetected, even with a key.
  The incentive was judged small.

## Today

- A unique index allows one non-voided result
  per sample, test, and modifiers.
- The application has no route that edits, voids, or deletes a result.
- Nothing in the database prevents a direct change.
- Intake computes a digest when it saves a result
  but never verifies it.
- The digest does not cover the result ID or creation time,
  which the database assigns afterwards.
- The digest is taken over the JSON form of the whole Go struct,
  so changing the struct would break later verification.
- `HASH_KEY` is not set in Docker Compose,
  and Intake then uses HMAC with an empty key.
  The [requirements](../reference/product-requirements.md#test-result-capture)
  call for plain SHA-256 when no key is configured.

The requirements already call for verification
of every result and sample record.

## Proposed levels

Each level adds to the one before.

| Level | Mechanism | What still gets through |
|---|---|---|
| Hard to change | Intake's database account cannot update or delete results | A database administrator |
| Tamper-evident | Unkeyed hash chain, verified | Anyone who recomputes the chain |
| Tamper-resistant | HMAC key | Theft of the key, removal of the newest rows |
| Externally provable | Checkpoints stored elsewhere | Changes since the last checkpoint |

Intake would log which level it is running at,
so that nobody assumes more than is configured.

## Hash chain

Each event's digest covers its own content
and the previous event's digest.
Editing, removing, or reordering an event
then breaks every link after it.

- A sequence number, included in the digest, defines order.
  It comes from the chain head rather than a PostgreSQL sequence,
  which leaves gaps when transactions roll back.
- A one-row chain head holds the latest sequence number and digest,
  and is locked and updated in the transaction that inserts an event.
  Inserts therefore happen one at a time.
- Each event stores the previous digest.
- One chain covers the installation.
  With a chain per sample,
  removing a whole sample would go unnoticed.
- The digest covers a fixed, versioned set of fields,
  including identity and time.
- Samples are protected by their own digests rather than the chain.
  If a client needs voids that cannot be reversed,
  voids can also be added to the chain as events.
- Chained rows are never updated,
  so the `voided_*` columns on `test_results` would likely go.

Starting the chain early matters:
existing rows can only be chained as they are at that moment.

## Verification

- On read, recompute the event's digest
  and check its links to its neighbors.
- On a schedule, walk the chain and raise an alert on any break.
  Reads alone miss damage that nobody reads near.
  Incremental walks can be frequent,
  with full walks less often to catch changes to older events.

## Responding to a break

Verification is never suspended.
The response to a failure is configurable.

| Policy | On detecting a break |
|---|---|
| Warn | Alert, flag the affected data, carry on |
| Quarantine | Also block and exclude the affected samples (suggested default) |
| Halt | Stop accepting readings until resolved |

Unresolved breaks should stay visible to Quality Managers.

The chain detects a missing event but does not say what it held,
or which sample it belonged to.

- **Restore** only the affected rows from a backup or another copy.
  Genuine rows fit the chain exactly.
  Rolling back the whole database would lose later readings.
- **Acknowledge** an unrecoverable break:
  a Quality Manager records what is known as a new chained event.
  The chain is never recomputed, so the gap remains visible.

## External checkpoints

A checkpoint is the latest sequence number and digest.
It can go to write-once object storage,
a trusted timestamping service,
or an email to the client's quality manager.
It is only as trustworthy
as that destination is hard for local administrators to alter.

Intake would speak the S3 API,
with a configurable endpoint and credentials,
and checkpointing would be off when none is configured.

For Docker Compose, [SeaweedFS](https://github.com/seaweedfs/seaweedfs)
is the suggested optional service.
It is Apache-2.0 licensed, and its
[documentation](https://github.com/seaweedfs/seaweedfs/wiki/S3-Object-Lock-and-Retention)
describes Object Lock in compliance mode.
This has not been tested here.
Object Lock must be enabled when the bucket is created,
and a compliance retention period cannot be shortened.

A store on the same host as the database does not protect
against that host's administrator.
External proof needs storage that someone else controls.

## Open questions

- How existing results and their digests are migrated.
- The schema for sequence numbers, previous digests, and the chain head.
  Any schema change needs approval before it is written.
- How often verification and checkpoints run.
- How an HMAC key is supplied, rotated, and recorded per event.
- How levels and failure policies are configured, and by whom.
- How future multiple-input entry, with a result per input,
  identifies each reading without allowing one to be taken again.
- Where a second copy for recovery comes from.

Once settled, record the decisions as an
[architecture decision record](../architecture/README.md).
