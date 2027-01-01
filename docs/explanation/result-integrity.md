# Result integrity

QMEssentials offers configurable protection for recorded results, as decided
in the
[integrity ADR](../architecture/0007-offer-configurable-result-integrity-assurance.md).
This page explains intended mechanisms and their limits. The code and
migrations show what is implemented.

The levels are cumulative. Restricting Intake's database permissions makes
results harder to change through that account. Verified SHA-256 digests and
one chain across the installation make changed, removed, or reordered
results detectable while the chain head remains trustworthy. An HMAC key
kept outside the database makes recomputation harder for someone who only
controls the database. Independently stored checkpoints can prove what the
chain head was at an earlier time.

None of these mechanisms makes a result absolutely irrefutable. Someone who
controls the database can recompute an unkeyed chain. A stolen HMAC key can
permit forgery. Without an external checkpoint, an attacker can remove the
newest results and roll back the chain head. A checkpoint says nothing about
results recorded after it.

## Result digests

Intake stores each result with a digest such as `v1:3f9c…`, computed before
the insert over a canonical JSON form of everything recorded, including the
result's identity and times. The `v1` names that form. A change to it needs a
new version, since stored results never change.

The installation selects the digest algorithm. A configured `HASH_KEY` uses
HMAC-SHA-256 for every result; an empty key uses plain SHA-256. Verification
uses the active key and each key in the comma-separated `HASH_RETIRED_KEYS`
list. To rotate a key, set the new `HASH_KEY` and retain the old one in that
list for as long as any result uses it. Keys cannot contain commas.

Before the first chain baseline, `just digest-results -resign-unkeyed` can
sign verified unkeyed results with a newly configured `HASH_KEY`. An unkeyed
digest offers no assurance against changes made by someone with database
write access. After the baseline, changing to a first HMAC key requires a
controlled migration of the result digests and chain.

Intake verifies results when it reads them. A result is `verified`,
`mismatched` (changed, or signed with a key that is not configured), `missing`
(stored without a digest), or `unverifiable` (a version Intake does not know).

## Result chain

Each result has one installation-wide sequence number, an epoch, the preceding
chain hash, and its own chain hash. The chain hash covers the result digest,
sequence, epoch, and preceding hash. Intake advances a separate head row in the
same database transaction as a new result. Committed sequence numbers are
contiguous. The retained head makes deletion of the newest result detectable
while that head remains trustworthy.

The initial baseline verifies existing result digests and chains the results
by creation time and ID. Its integrity guarantee begins with the rows
present when the baseline is established.

Intake checks the head before each insert and neighboring links when reading
a result. It scans the full chain at startup and at least every 24 hours,
reading bounded batches and reporting progress. Integrity failures become
durable incident events visible to Quality Managers.

The response policy supports `warn`, `quarantine`, and `halt`. The default,
`quarantine`, blocks new results for affected samples. A gap with no known
sample blocks all new result intake. The policy is set with
`RESULT_INTEGRITY_POLICY`.

Restoring authentic rows can make the chain verify again. For an unresolved
break, a Quality Manager can record a reason and start a new epoch for future
results. The earlier chain and incident events remain available for audit.

## Sample digests

Each sample has its own digest, covering its identity, product, status, and
void details, made with the same keys as result digests. Intake sets it at
registration, replaces it on each status change, and verifies it when the
sample is read. Before changing a sample or recording a result for it, Intake
verifies the digest in the same transaction. A sample that fails is not
changed or re-signed.

Samples created before sample digests existed are signed once, when Intake
first starts with them. A digest that goes missing later is not filled in.
`just digest-results -resign-unkeyed` re-signs verified unkeyed samples along
with results, and only before the result chain starts. A retired key must stay
in `HASH_RETIRED_KEYS` while any sample or result uses it.

Voiding a sample changes its status and void details while leaving its results
untouched. Restoring an older sample row and digest can reverse that void
without detection; this is an accepted limit of the sample-voiding design.
