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

How digests are computed is set for the whole installation, not recorded on
each row. With `HASH_KEY` set, every result must verify with HMAC-SHA-256,
so relabelling a changed row as unkeyed does not help. Without it, digests are
plain SHA-256. To rotate a key, set the new one as `HASH_KEY` and list the old
ones, separated by commas, in `HASH_RETIRED_KEYS`; keys therefore cannot
contain commas. Verification tries each. Keep a retired key for as long as any
result uses it.

Configuring a first key leaves earlier unkeyed results failing verification
until they are deliberately re-signed with
`just digest-results -resign-unkeyed`, with the key in `.env`. Only digests
that still verify are replaced, but an unkeyed digest cannot show that a row
was left alone by someone able to write to the database.

Intake verifies results when it reads them. A result is `verified`,
`mismatched` (changed, or signed with a key that is not configured), `missing`
(stored without a digest), or `unverifiable` (a version Intake does not know).

## Samples and responses

Samples have their own digests. Voiding a sample changes its status and void
details while leaving its results untouched. Restoring an older sample row
and digest can reverse that void without detection; this is an accepted
limit of the sample-voiding design.

When verification fails, the default response quarantines samples known to
be affected and halts new result intake if a missing result cannot be tied
to a sample. Quality Managers must be able to see unresolved failures.
Recovery preserves the evidence of the break rather than silently replacing
the stored digests.
