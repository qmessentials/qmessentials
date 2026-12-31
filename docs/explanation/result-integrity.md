# Result integrity

QMEssentials protects recorded results at a strength chosen for each
single-tenant deployment. The
[integrity decision](../architecture/0007-protect-recorded-results-with-versioned-digests-and-a-chain.md)
defines the digest format, result chain, verification, key handling, and
response to a break. It describes intended behavior; the code and migrations
show what is implemented.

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

Samples have their own digests. Voiding a sample changes its status and void
details while leaving its results untouched. Restoring an older sample row
and digest can reverse that void without detection; this is an accepted
limit of the sample-voiding design.

When verification fails, the default response quarantines samples known to
be affected and halts new result intake if a missing result cannot be tied
to a sample. Quality Managers must be able to see unresolved failures.
Recovery preserves the evidence of the break rather than silently replacing
the stored digests.
