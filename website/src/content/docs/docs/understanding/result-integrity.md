---
title: How result integrity works
description: What QMEssentials verifies, how it responds to a break, and the limits of its evidence.
---

QMEssentials checks recorded test results
for changes and missing links in their history.
This gives Quality Managers evidence to investigate a result's integrity.
A successful check means the stored data matches the evidence available
to this installation at the time of the check.
It does not, by itself, prove who made a measurement
or make a result impossible to dispute.

## What is checked

Each accepted test result has a **digest**
calculated from its stored identity, value, test and specification context,
submitter information, and timestamps.
If one of those covered fields changes later,
the result will no longer match its digest.

Results also belong to one installation-wide **chain**.
Each link includes the result digest, its sequence number, and the preceding link.
The chain helps reveal a result that was changed, removed, or placed out of sequence.
A new result and its chain link are recorded together,
so an unsuccessful submission does not leave a committed gap.

Verification can report a result as verified, missing, mismatched, or unverifiable.
**Verified** means the result and checked links agree with the stored evidence;
it is not an approval of the measurement or its specification outcome.

## When checks happen

Before accepting a new result,
QMEssentials checks the chain head against the latest committed result.
When a result is read, it checks that result and its neighboring links.
These checks can reveal local problems promptly,
but a read of one result cannot establish that the entire history is intact.

QMEssentials scans the full chain at startup before accepting results,
then at least every 24 hours while it runs.
The **Result integrity** page shows the current scan's progress,
the last scan time, any scan error, and breaks found in the last scan.
QMEssentials pauses new result entry while a scan is running
or if a scan cannot complete,
except when the installation is explicitly configured to use the warn policy.

## How samples are checked

Each sample also has a digest, covering its serial number, product, status, and
any void details. QMEssentials checks it when the sample is read and before any
change to the sample or its results. If the check fails, the sample's page says
so, and the sample cannot be changed, voided, or given new results. A failed
sample check is not listed on the **Result integrity** page.

Restoring an earlier copy of a sample together with its earlier digest would not
be detected. This could reverse a [void](/docs/how-to/void-a-sample/) for
someone with direct access to the database.

## What happens when a break is found

A failed check becomes an integrity incident
visible to Quality Managers on the **Result integrity** page.
The page shows the active response policy, unresolved breaks,
and recent incident history.
Where QMEssentials can identify a sample, it includes that sample in the report.
A missing result may leave a gap that cannot be attributed to a sample.

The installation's response policy controls new result entry:

| Policy                   | Effect of an unresolved break                                                                                                   |
| ------------------------ | ------------------------------------------------------------------------------------------------------------------------------- |
| **Warn**                 | Reports the break and continues to accept results.                                                                              |
| **Quarantine** (default) | Pauses results for an identifiable affected sample. If the break cannot be attributed to a sample, pauses all new result entry. |
| **Halt**                 | Pauses all new result entry.                                                                                                    |

An incident is not silently repaired.
If authentic data is restored, a full scan can verify that the break is gone;
a Quality Manager can then resolve the incident with a reason.
Alternatively, a Quality Manager can record a reason
and start a new chain segment that acknowledges the unresolved breaks.
New results can be chained from that point,
while the broken history and the decision remain in the incident record.
Starting a segment does **not** make the earlier results verified.

## What the evidence can and cannot establish

An installation can use either unkeyed digests
or digests protected by a configured secret key.
With unkeyed digests,
someone who can change stored results can also calculate replacement digests.
A secret key makes that harder for someone who has database access but not the key.
The **Result integrity** page shows the response policy;
it does not show whether a secret key is configured.
Ask your IT team which protection is active and how the key is protected.

The chain and its head are stored within the installation.
Someone with sufficient control over the application, database, keys, and backups
could replace both the results and their local evidence.
QMEssentials does not currently provide an independent external checkpoint
that would prove the earlier state to a third party.
Treat integrity status as evidence for investigation and governance,
not as an absolute guarantee of non-repudiation.
