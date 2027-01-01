-- Existing results remain unchained until Intake verifies their digests and
-- establishes the first chain baseline. New writes must not start before then.
alter table test_results
add column chain_sequence bigint null,
add column chain_epoch integer null,
add column previous_chain_hash text null,
add column chain_hash text null,
add constraint test_results_chain_fields_together check (
    (chain_sequence is null and chain_epoch is null and previous_chain_hash is null and chain_hash is null)
    or (
        chain_sequence is not null and chain_sequence > 0
        and chain_epoch is not null and chain_epoch > 0
        and chain_hash is not null and chain_hash <> ''
        and (previous_chain_hash is null or previous_chain_hash <> '')
    )
),
add constraint test_results_chain_sequence_unique unique (chain_sequence);

-- Intake checks for pre-baseline rows before writing a new result.
create index test_results_unchained
on test_results (id)
where chain_sequence is null;

-- Lock this one row while checking the current head and inserting a result.
-- Advancing it in the result transaction makes rolled-back sequences reusable.
-- The retained head also reveals deletion of the newest result.
create table result_chain_head
(
    id boolean primary key default true check (id),
    current_epoch integer not null default 1 check (current_epoch > 0),
    last_sequence bigint not null default 0 check (last_sequence >= 0),
    last_hash text null,
    constraint result_chain_head_hash_present check (
        (last_sequence = 0 and last_hash is null)
        or (last_sequence > 0 and last_hash is not null and last_hash <> '')
        or (last_sequence > 0 and current_epoch > 1 and last_hash is null)
    )
);

insert into result_chain_head (id) values (true);

-- Detection, Quality Manager decisions, and recovery are separate events with
-- one incident_id. Result and sample IDs are deliberately not foreign keys:
-- an incident must survive deletion of the record it describes.
create table result_integrity_events
(
    id bigint generated always as identity primary key,
    incident_id uuid not null,
    event_type text not null,
    occurred_at timestamp with time zone not null default now(),
    actor_id text null,
    chain_epoch integer null,
    chain_sequence bigint null,
    result_id uuid null,
    serial_number text null,
    response_policy text null,
    details text not null,
    constraint result_integrity_events_policy_valid check (
        response_policy is null or response_policy in ('warn', 'quarantine', 'halt')
    )
);

create index result_integrity_events_incident_order
on result_integrity_events (incident_id, id);

create index result_integrity_events_sample_order
on result_integrity_events (serial_number, id)
where serial_number is not null;
