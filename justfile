set dotenv-load := true

default:
    @just --list

run-services:
    docker compose up --build

[working-directory("src/web")]
run-web:
    npm run dev

[working-directory("src/utils")]
migrate-configuration:
    go run . migrate-db \
        --host "$CONFIGURATION_DB_HOST" \
        --port "$CONFIGURATION_DB_PORT" \
        --database "$CONFIGURATION_DB_NAME" \
        --user "$CONFIGURATION_DB_USER" \
        --password "$CONFIGURATION_DB_PASSWORD" \
        --path ../db-migrations/configuration

[working-directory("src/utils")]
migrate-intake:
    go run . migrate-db \
        --host "$INTAKE_DB_HOST" \
        --port "$INTAKE_DB_PORT" \
        --database "$INTAKE_DB_NAME" \
        --user "$INTAKE_DB_USER" \
        --password "$INTAKE_DB_PASSWORD" \
        --path ../db-migrations/intake

[working-directory("src/utils")]
migrate-subscription:
    go run . migrate-db \
        --host "$SUBSCRIPTION_DB_HOST" \
        --port "$SUBSCRIPTION_DB_PORT" \
        --database "$SUBSCRIPTION_DB_NAME" \
        --user "$SUBSCRIPTION_DB_USER" \
        --password "$SUBSCRIPTION_DB_PASSWORD" \
        --path ../db-migrations/subscription

[working-directory("src/utils")]
migrate-auth:
    go run . migrate-db \
        --host "${AUTH_DB_HOST:-$CONFIGURATION_DB_HOST}" \
        --port "${AUTH_DB_PORT:-$CONFIGURATION_DB_PORT}" \
        --database "${AUTH_DB_NAME:-$CONFIGURATION_DB_NAME}" \
        --user "${AUTH_DB_USER:-$CONFIGURATION_DB_USER}" \
        --password "${AUTH_DB_PASSWORD:-$CONFIGURATION_DB_PASSWORD}" \
        --path ../db-migrations/auth

migrate-all:
    just migrate-configuration
    just migrate-intake
    just migrate-subscription
    just migrate-auth

lint-sql:
    sqlfluff lint $(git ls-files '*.sql')

fix-sql:
    sqlfluff fix $(git ls-files '*.sql')

# Load the development seed data and give its results digests.
seed-data:
    docker compose exec -T postgres psql -q -v ON_ERROR_STOP=1 --single-transaction \
        -U "${INTAKE_DB_USER:-postgres}" -d "${INTAKE_DB_NAME:-qmessentials}" \
        < test/data/scripts/local-dev-setup.sql
    just digest-results

# Sign results stored without a digest, such as seed data.
[working-directory("src/intake")]
digest-results *args:
    DB_HOST=localhost DB_PORT="${DIGEST_DB_PORT:-5433}" \
    DB_USER="${INTAKE_DB_USER:-postgres}" DB_PASSWORD="${INTAKE_DB_PASSWORD:-postgres}" \
    DB_NAME="${INTAKE_DB_NAME:-qmessentials}" \
    go run ./cmd/digest {{args}}

# Delete all local data, then rebuild, migrate and seed the database.
[confirm("This deletes every local Compose volume. Continue?")]
reset-data:
    docker compose down -v
    docker compose up -d --build --wait intake
    just seed-data
    docker compose up -d --build
