# Domain model

```mermaid
erDiagram
    PRODUCT ||--o{ SAMPLE : has
    PRODUCT ||--o{ PRODUCT_PARSING_SCHEME_VERSION : maps
    PARSING_SCHEME ||--o{ PARSING_SCHEME_VERSION : versions
    PARSING_SCHEME_VERSION ||--o{ PRODUCT_PARSING_SCHEME_VERSION : assigned
    PRODUCT ||--o{ PRODUCT_TEST : configures
    TEST ||--o{ PRODUCT_TEST : participates_in
    SAMPLE ||--o{ TEST_RESULT : produces
    PRODUCT_TEST ||--o{ TEST_RESULT : interprets
    SUBSCRIPTION ||--o{ SUBSCRIPTION_HIT : matches
    TEST_RESULT ||--o{ SUBSCRIPTION_HIT : causes
    SUBSCRIPTION_HIT ||--o{ NOTIFICATION : creates
```

## Products, samples, and tests

A product is identified by part number.
A sample is identified by serial number and represents an instance of a product.
It is either available or not available for testing.
A parsing scheme extracts metadata from sample serial numbers using a regular
expression, Lua script, or webhook. Parsing schemes are separate, versioned
entities. A product maps to a parsing-scheme version for an effective time span;
an open beginning or ending date has no bound. The version applicable when a
sample is created interprets that sample's serial number.
Lua scripts execute in a QMEssentials sandbox; webhook parsers are external.
Lua parsing is a pure function: it receives a serial number and returns the
metadata data structure defined by the parsing model. It has no filesystem,
network, database, or system access.
Every parsing-scheme version defines a JSON Schema for that metadata. A parser
output that does not satisfy the schema fails parsing and triggers the
producer-notification process.

The [product requirements](product-requirements.md#sample-metadata) define
parser execution, retry, rejection, and webhook behavior.

A test has a stable canonical name distinct from its user-facing display name.
Product-test configuration determines which tests apply to a product,
their presentation order, allowed modifiers, units, precision,
specification limits, criticality, supporting documentation, and result-input
behavior. It may enable an optional free-text comment on result entry.

## Test results

A test result is identified in the domain by:

- sample serial number
- product part number
- canonical test name
- applicable modifiers

Product-test sequence controls presentation and execution order;
it is not part of result identity.

A result carries a snapshot of the fields needed to interpret it,
including its unit, decimal precision,
and effective minimum and maximum specification values.
It records the parsing-scheme version that interpreted its sample serial number.

Results are numeric measurements. A product-test configuration may allow a user
to enter an unbounded set of numeric input values. It determines whether the
system records one result derived from the average, minimum, maximum, median,
or count of those values, or records a separate result for each input value.
In separate-result mode, each recorded result retains a one-element input array;
the entry session is not retained as a separate group.
A result may retain an optional free-text comment when its product-test
configuration enables comments.

Recorded results are never changed or deleted. Voiding is a sample-level
exception for input errors, recorded on the sample itself. Its results remain
stored, while current-state projections exclude all results from a voided
sample. The current effective-results projection is a materialized view with
one row per result from a non-voided sample. A voided sample cannot receive new
results or be reopened; correcting its readings may require rework.

A voided sample records the acting Quality Manager, timestamp, and required
reason, and may include an optional comment. The manager must not have
submitted any recorded result for the sample.

A sample void emits a NATS `sample-history-invalidated` event carrying the
sample identity. New results use the normal incremental result-event path.
Result timestamps order results for users; calculations do not depend on
input-event order. Each result and sample record carries a digest
computed by Intake from deterministic canonical JSON and verified when read.
Results also form one verifiable installation-wide chain. When HMAC is
configured, Intake uses one active key from environment-appropriate secret
management and retains historical keys for verification. The
[integrity decision](../architecture/0007-protect-recorded-results-with-versioned-digests-and-a-chain.md)
explains the approach and limits of these protections.

## Subscriptions

A subscription contains a text rule owned by a user
and has a version and activation state.
Rules select test results using product and sample metadata,
test details, result characteristics,
and—where statistical evaluation is required—a time window.

Subscription hits associate matching subscriptions with source results.
Notification enrollments describe how interested users should be notified;
notification records track delivery work arising from a hit.
