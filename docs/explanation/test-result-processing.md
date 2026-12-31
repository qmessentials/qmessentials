# Test-result processing

A result begins as a value for a test configured for a sample's product.
Its identity and relationships are defined
in the [domain model](../reference/domain-model.md).

## Submission and outcomes

Intake accepts results asynchronously,
so a successful request means a submission was received,
not that a result was saved.

```mermaid
sequenceDiagram
    participant P as Producer
    participant I as Intake API
    participant Q as NATS JetStream
    participant C as Intake consumer
    P->>I: submission
    I->>Q: queue with submitting user
    I-->>P: received
    Q->>C: submission
    C->>C: check sample, configuration, modifiers, duplicates
    C->>C: save result, if valid
    C->>Q: outcome
    Q-->>I: submitting user's outcomes
    I-->>P: server-sent event
```

A submission is a proposed test result.
The producer supplies an identifier for the submission,
the sample, test, modifiers, and value.
Intake adds the submitting user,
and rejects only malformed requests immediately.
Queued submissions wait, without expiring, until they are decided.
When the queue is full, Intake refuses new submissions
rather than discard any it has received.

The consumer decides everything that depends on stored data.
It takes the unit, precision, and specification limits
from the configuration service, not from the producer.
A rejection is final and saves nothing.
Temporary failures are retried only briefly,
because the producer is waiting,
and a failure is reported when retries run out.
The submission identifier lets a redelivered submission
be recognized rather than rejected as a duplicate.

Each decision produces an outcome: accepted, rejected, or failed,
with a reason for the latter two.
Outcomes are a short buffer for live feedback, grouped by submitting user:
they are retained for about ten minutes by default.
The browser receives them as server-sent events through the API gateway,
and a browser reconnecting within that time resumes where it stopped.
Saved results, not outcomes, are the authoritative record.

The stream only needs to carry messages from server to browser,
which is why it uses server-sent events rather than a WebSocket.
It ends periodically so that the gateway
checks the session and roles again.

## Captured result

When Intake captures the result,
it records the result identity
and a snapshot of the fields needed to interpret the value:

- sample serial number and product part number
- canonical test name and applicable modifiers
- result value, unit, and decimal precision
- effective minimum and maximum specification values

This snapshot preserves what the result meant when it was recorded.
Later configuration changes therefore
do not silently change the interpretation of a historical result.

After Intake persists the result, it publishes a versioned enriched event.
The [architecture's result-event flow](architecture.md#result-event-flow)
describes how the broker, calculation engine, and subscription service process it.

Stable event identities and idempotent consumers
prevent redelivery from altering statistics or notifying twice.
Retained events support recovery of rebuildable processing state.
