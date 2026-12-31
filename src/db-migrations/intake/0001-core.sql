create table samples
(
    id int generated always as identity primary key,
    serial_number text not null unique,
    part_number text not null,
    status text not null, --examples: "in progress", "completed", "archived"
    created_at timestamp with time zone not null default now(),
    updated_at timestamp with time zone not null default now()
);

create table test_results
(
    id uuid default uuidv7() primary key,
    serial_number text not null references samples (serial_number),
    part_number text not null,
    canonical_test_name text not null,
    modifiers text [] null,
    test_result double precision not null,
    unit text not null references test_units (unit),
    decimal_places int not null,
    --at execution time (keeps from having to version test configurations)
    min_value double precision null,
    max_value double precision null,
    hash_value text not null,
    submitted_by text null,
    submission_id uuid null,
    created_at timestamp with time zone not null default now(),
    updated_at timestamp with time zone not null default now(),
    -- Enforced here because a queued submission can be delivered more than
    -- once, possibly concurrently, and must be stored only once.
    constraint test_results_submission_id_unique unique (submission_id),
    constraint test_results_digest_present check (hash_value <> '')
);

-- Enforced here because concurrent submissions could both pass an application
-- check for an existing result. Intake stores modifiers sorted, so their order
-- does not affect identity.
create unique index test_results_active_identity_unique
on test_results (serial_number, canonical_test_name, (coalesce(modifiers, '{}'::text [])));
