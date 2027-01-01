-- Values parsed from the serial number when the sample was created. Null when
-- the product had no parser.
alter table samples
add column metadata jsonb null,
add constraint samples_metadata_is_object check (
    jsonb_typeof(metadata) = 'object'
);
