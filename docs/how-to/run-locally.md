# Run QMEssentials locally

## Prerequisites

- Docker with Docker Compose
- Go, for running or testing services outside containers
- Node.js and npm, for the web application
- Python 3, for SQL linting
- [`just`](https://github.com/casey/just), for repository commands

## Configure the environment

The Compose file supplies development defaults for most service settings.
Create or update the root `.env` for values specific to your machine.
The web application reads its development settings from `src/web/.env.development`.

Do not commit credentials or production secrets.

## Start backend services

From the repository root, run:

```sh
just run-services
```

This builds and starts PostgreSQL, NATS, database migrations, the API gateway,
and the backend services defined in `docker-compose.yml`.

The API gateway listens on `http://localhost:8080`.
PostgreSQL is exposed to the host on port `5433`,
and NATS exposes its client and monitoring ports on `4222` and `8222` respectively.
Compose mounts the `nats-data` volume at JetStream's storage directory,
so queued submissions and retained outcomes survive NATS container recreation.
NATS needs persistent storage on other platforms too. On Kubernetes, use a
StatefulSet with a PersistentVolumeClaim for JetStream's storage directory.

### NATS streams

Intake owns the `TEST_RESULTS` and `TEST_OUTCOMES` streams. It creates them
when it connects to NATS, and applies its current settings to existing ones,
so no separate setup step is needed on any platform. Set these in `.env`,
or in Intake's environment, to change the limits:

| Variable                  | Default              | Meaning                                |
| ------------------------- | -------------------- | -------------------------------------- |
| `TEST_RESULTS_MAX_BYTES`  | `268435456` (256 MiB) | Size of the queue of submissions       |
| `TEST_OUTCOMES_MAX_BYTES` | `67108864` (64 MiB)   | Size of the retained outcomes          |
| `TEST_OUTCOMES_MAX_AGE`   | `10m`                 | How long an outcome is retained        |

A change takes effect when Intake restarts. Queued submissions never expire.
A full queue refuses new submissions and keeps those it has, including when
its limit is lowered below its current size. A full outcome stream discards
the oldest outcomes, and lowering either outcome limit discards those beyond it.
NATS reserves both byte limits from its JetStream storage. If they do not fit,
Intake cannot configure the streams, so it reports not ready and exits after
two minutes. Intake also leaves other stream settings, such as the number of
replicas, as an operator set them.

Intake's `/health` endpoint is a readiness check: it returns 503 while the
test-result consumer is unavailable and 200 after consumption resumes.
`/live` is a liveness check and remains healthy during a NATS outage.
Use `/health` for traffic routing and `/live` for restart probes on other
orchestrators. Intake retries NATS connections indefinitely. If NATS is
connected but the consumer cannot be restored for two minutes, Intake exits;
Compose restarts it through `restart: on-failure`.

## Start the web application

Install its dependencies once:

```sh
cd src/web
npm install
cd ../..
```

Then run:

```sh
just run-web
```

The web application starts at `http://localhost:5174` by default. Vite prints
the browser URL when it starts.

## Run database migrations manually

With the corresponding database environment variables set,
run one migration stream or all streams:

```sh
just migrate-configuration
just migrate-intake
just migrate-subscription
just migrate-auth
just migrate-all
```

Compose normally runs migrations through its `migrate` service.
The auth stream uses `AUTH_DB_*` settings when present and otherwise
shares the configuration database connection. See
[Manage user credentials](manage-user-credentials.md) for account setup.

## Load development data

With the services running, load the seed products, tests, a sample, and its
results:

```sh
just seed-data
```

The seed SQL inserts unsigned results. `just seed-data` signs them using
`HASH_KEY` from `.env` when configured, then establishes the initial chain
baseline. Without a key, it uses SHA-256.
`just digest-results` runs the signing and baseline steps independently.
Digest rewriting is disabled after the baseline.

To start over, `just reset-data` deletes every local Compose volume, including
users and NATS data, then rebuilds, migrates, and seeds. A database created
before Intake's migrations were combined into one needs this once, because it
would otherwise skip the new file.

## Lint SQL

Create a virtual environment and install the development dependency:

```sh
python3 -m venv .venv
.venv/bin/pip install -r requirements-dev.txt
```

Then run:

```sh
just lint-sql
```

`just fix-sql` applies SQLFluff's safe automatic formatting fixes.
