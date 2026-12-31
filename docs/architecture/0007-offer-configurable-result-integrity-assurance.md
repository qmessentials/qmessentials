# 7. Offer configurable result integrity assurance

Date: 2026-12-31

## Status

Accepted

## Context

QMEssentials must preserve trust in recorded quality results. Deployments
have different needs and resources for protecting those results. No single
local safeguard can make a result absolutely irrefutable to someone who
controls the application, database, and its backups.

## Decision

QMEssentials offers configurable levels of protection for recorded results.
Each level describes the changes it can prevent or reveal, the evidence it
retains, and the limits of its guarantee. A deployment can select a level
appropriate to its needs and can tell which level is active.

Claims about integrity must match the protection actually configured and
working. Verification failures remain visible and must not be silently
erased. QMEssentials does not make an unqualified claim of irrefutability.

## Consequences

Stronger levels may require additional infrastructure, operational care, and
recovery procedures. Product requirements and implementation stories define
the mechanisms and behavior of each level. Those details can change without
amending this decision, provided the stated guarantees remain accurate.
