-- The JSON Schema that a product's parsed serial-number metadata must satisfy.
alter table products
add column metadata_schema jsonb null,
add constraint products_metadata_parser_complete check (
    num_nulls(metadata_type, metadata_selector, metadata_schema) in (0, 3)
);
