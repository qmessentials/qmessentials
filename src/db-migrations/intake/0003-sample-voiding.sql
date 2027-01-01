alter table samples
add column voided_by text null,
add column voided_at timestamp with time zone null,
add column void_reason text null,
add column void_comment text null,
add column invalidation_published_at timestamp with time zone null,
add column hash_value text null;

-- Finds voided samples whose event still needs publishing.
create index samples_invalidation_pending
on samples (id)
where voided_at is not null and invalidation_published_at is null;

-- One row, recording that existing samples have received their digests.
create table sample_digest_baseline
(
    id boolean primary key default true check (id),
    established_at timestamp with time zone null
);

insert into sample_digest_baseline (id) values (true);
