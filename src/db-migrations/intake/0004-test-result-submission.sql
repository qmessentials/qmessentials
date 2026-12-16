alter table test_results
add column submitted_by text null,
add column submission_id uuid null;

-- Enforced here because a queued submission can be delivered more than once,
-- possibly concurrently, and must be stored only once.
alter table test_results
add constraint test_results_submission_id_unique unique (submission_id);

-- Enforced here because concurrent submissions could both pass an application
-- check for an existing result. Intake stores modifiers sorted, so their order
-- does not affect identity.
create unique index test_results_active_identity_unique
on test_results (serial_number, canonical_test_name, (coalesce(modifiers, '{}'::text [])))
where voided_at is null;
