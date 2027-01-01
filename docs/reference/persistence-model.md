# Persistence model

This reference describes PostgreSQL tables by owning service. Domain concepts
and relationships are described in the [domain model](domain-model.md).

All data-owning services keep migration bookkeeping in `schema_migrations`:

| Column                     | Type                     | Notes                      |
| -------------------------- | ------------------------ | -------------------------- |
| `domain`, `version_number` | `text`, `int`            | Composite primary key      |
| `applied_at`               | timestamp with time zone | Migration application time |

## Configuration

### `products`

| Column                               | Type                     | Notes                                                 |
| ------------------------------------ | ------------------------ | ----------------------------------------------------- |
| `id`                                 | identity integer         | Primary key                                           |
| `part_number`, `product_name`        | text                     | Part number is unique                                 |
| `is_active`                          | boolean                  | Active product flag                                   |
| `metadata_type`                      | text                     | Parser type, such as `regex`                          |
| `metadata_selector`                  | text                     | Regular expression, Lua script, or webhook settings   |
| `metadata_schema`                    | JSONB                    | JSON Schema for parser output; set with type and selector, or all three null |
| `created_at`, `updated_at`           | timestamp with time zone | Audit timestamps                                      |

### `test_unit_categories`

| Column                     | Type                     | Notes                |
| -------------------------- | ------------------------ | -------------------- |
| `category`                 | text                     | Primary key          |
| `is_active`                | boolean                  | Active category flag |
| `created_at`, `updated_at` | timestamp with time zone | Audit timestamps     |

### `test_units`

| Column                                    | Type                     | Notes                             |
| ----------------------------------------- | ------------------------ | --------------------------------- |
| `unit`                                    | text                     | Primary key                       |
| `unit_category`                           | text                     | References `test_unit_categories` |
| `unit_abbreviation`, `measurement_system` | text                     | Display and system metadata       |
| `is_active`                               | boolean                  | Active unit flag                  |
| `created_at`, `updated_at`                | timestamp with time zone | Audit timestamps                  |

### `tests`

| Column                               | Type                     | Notes                                                 |
| ------------------------------------ | ------------------------ | ----------------------------------------------------- |
| `id`                                 | identity integer         | Primary key                                           |
| `canonical_test_name`, `test_name`   | text                     | Canonical name is unique; `test_name` is display text |
| `test_unit_category`                 | text                     | Optional unit-category reference                      |
| `documentation_references`           | text array               | Supporting documentation                              |
| `are_modifiers_allowed`, `is_active` | boolean                  | Test behavior and availability                        |
| `created_at`, `updated_at`           | timestamp with time zone | Audit timestamps                                      |

### `modifiers` and `test_allowed_modifiers`

| Table                    | Columns                                                             | Purpose                      |
| ------------------------ | ------------------------------------------------------------------- | ---------------------------- |
| `modifiers`              | `modifier` (PK), `is_active`, audit timestamps                      | Catalog of modifier values   |
| `test_allowed_modifiers` | `test_id`, `modifier` (composite PK), `is_active`, audit timestamps | Modifiers allowed for a test |

### `product_test_configurations`

| Column                     | Type                     | Notes                                    |
| -------------------------- | ------------------------ | ---------------------------------------- |
| `id`                       | identity integer         | Primary key                              |
| `product_id`, `test_id`    | integer                  | References product and test              |
| `specific_modifiers`       | text array               | Optional modifier-specific configuration |
| `unit`, `decimal_places`   | text, integer            | Display and measurement format           |
| `min_value`, `max_value`   | double precision         | Optional specification limits            |
| `product_test_sequence`    | integer                  | Unique within a product                  |
| `is_critical`, `is_active` | boolean                  | Configuration behavior and availability  |
| `documentation_references` | text array               | Supporting documentation                 |
| `result_input_behavior`    | text                     | References `result_input_behaviors`      |
| `result_comment_enabled`   | boolean                  | Enables an optional result comment       |
| `created_at`, `updated_at` | timestamp with time zone | Audit timestamps                         |

### `result_input_behaviors`

| Column                     | Type                     | Notes                                                                                    |
| -------------------------- | ------------------------ | ---------------------------------------------------------------------------------------- |
| `behavior`                 | text                     | Primary key: `single`, `average`, `minimum`, `maximum`, `median`, `count`, or `separate` |
| `is_active`                | boolean                  | Active behavior flag                                                                     |
| `created_at`, `updated_at` | timestamp with time zone | Audit timestamps                                                                         |

### `product_metadata_definitions`

The product's `metadata_schema` is authoritative for metadata
structure and types. These rows are the product's queryable-field catalog.

| Column                       | Type                     | Notes                           |
| ---------------------------- | ------------------------ | ------------------------------- |
| `product_id`, `metadata_key` | integer, text            | Composite primary key           |
| `value_type`                 | text                     | Derived from the product's JSON Schema |
| `is_active`                  | boolean                  | Makes a schema-defined field available for querying |
| `created_at`, `updated_at`   | timestamp with time zone | Audit timestamps                |

### `void_reasons`

| Column                     | Type                     | Notes              |
| -------------------------- | ------------------------ | ------------------ |
| `reason`                   | text                     | Primary key        |
| `is_active`                | boolean                  | Active reason flag |
| `created_at`, `updated_at` | timestamp with time zone | Audit timestamps   |

## Intake

### `samples`

| Column                     | Type                     | Notes                            |
| -------------------------- | ------------------------ | -------------------------------- |
| `id`                       | identity integer         | Primary key                      |
| `serial_number`            | text                     | Unique external identity         |
| `part_number`              | text                     | Product identity snapshot        |
| `status`                   | text                     | Current sample state             |
| `metadata`                 | JSONB                    | Values parsed from the serial number at creation; null without a parser |
| `voided_by`, `voided_at`   | text, timestamp with time zone | Acting Quality Manager and time; null unless voided |
| `void_reason`, `void_comment` | text                  | Required reason and optional comment when voided |
| `invalidation_published_at` | timestamp with time zone | When the void was announced; null while pending |
| `hash_value`               | text                     | Versioned digest of identity, product, status, metadata, and void details |
| `created_at`, `updated_at` | timestamp with time zone | Audit timestamps                 |

Voiding sets the sample status to `INVALIDATED`, fills the void columns, and
updates the digest. The sample's results are not changed; queries for active
results exclude them.

### `sample_digest_baseline`

One row whose `established_at` records that samples created before sample
digests have been signed. Intake does this once.

### `test_results`

| Column                                                             | Type                                     | Notes                                                  |
| ------------------------------------------------------------------ | ---------------------------------------- | ------------------------------------------------------ |
| `id`                                                               | UUID                                     | Primary key                                            |
| `serial_number`, `part_number`, `canonical_test_name`, `modifiers` | text, text, text, text array             | Result identity snapshot                               |
| `submitted_by`                                                     | text                                     | User who submitted the result                          |
| `submission_id`                                                    | UUID                                     | Unique identity of the submission                      |
| `result_value`, `input_values`                                     | double precision, double precision array | Numeric measurement and original input values          |
| `unit`, `decimal_places`, `min_value`, `max_value`                 | measurement fields                       | Interpretation snapshot                                |
| `result_comment`                                                   | text                                     | Optional comment                                       |
| `created_at`                                                       | timestamp with time zone                 | User-facing order                                      |
| `hash_value`                                                       | text                                     | Versioned digest of canonical JSON; never empty        |

Rows are authoritative and are never updated or deleted. Intake inserts and
reads them directly; message replay is reserved for recovery. Current-state
projections are derived and can be rebuilt from them.

## Subscription

### `subscriptions`

| Column                       | Type                     | Notes                          |
| ---------------------------- | ------------------------ | ------------------------------ |
| `id`                         | identity integer         | Primary key                    |
| `owner_user_id`, `rule_text` | text                     | Rule ownership and source text |
| `version_id`, `is_active`    | integer, boolean         | Revision and activation state  |
| `created_at`, `updated_at`   | timestamp with time zone | Audit timestamps               |

### `subscription_notification_enrollments`

| Column                           | Type                     | Notes                        |
| -------------------------------- | ------------------------ | ---------------------------- |
| `id`                             | identity integer         | Primary key                  |
| `subscription_id`                | integer                  | References `subscriptions`   |
| `notification_type`, `is_active` | enum, boolean            | Channel and activation state |
| `created_at`, `updated_at`       | timestamp with time zone | Audit timestamps             |

### Channel enrollment tables

| Table                                         | Columns                             | Purpose           |
| --------------------------------------------- | ----------------------------------- | ----------------- |
| `subscription_notification_email_enrollments` | enrollment ID (PK), `email_address` | Email destination |
| `subscription_notification_sms_enrollments`   | enrollment ID (PK), `phone_number`  | SMS destination   |

### `subscription_hits`

| Column                              | Type                     | Notes                                   |
| ----------------------------------- | ------------------------ | --------------------------------------- |
| `id`                                | identity bigint          | Primary key                             |
| `subscription_id`, `test_result_id` | integer, UUID            | Matching subscription and source result |
| `created_at`                        | timestamp with time zone | Match time                              |
| unique key                          | subscription and result  | Prevents duplicate hits                 |

### `subscription_notifications`

| Column                                                           | Type                     | Notes                                 |
| ---------------------------------------------------------------- | ------------------------ | ------------------------------------- |
| `id`                                                             | identity bigint          | Primary key                           |
| `subscription_hit_id`, `subscription_notification_enrollment_id` | bigint, integer          | Source hit and destination enrollment |
| `notification_status`                                            | text                     | Delivery-work status                  |
| `created_at`, `updated_at`                                       | timestamp with time zone | Audit timestamps                      |
