# Way of working

This repository is read-only, click on "Use this template" => "Create a new repository" and work on your copy just as you would on a live one. \
Please make sure the first commit on your repo is the fresh copy of the original repository, please start your work from the second commit only. \
Once you are satisfied with your work, please send your public repository url to the hiring manager.

# Hiring instructions

Please refer to [these instructions](INSTRUCTIONS.md).

# Ads API

A small Go HTTP API around a single domain: *ads* (classified ads).

The API needs an up-and-running postgres database, which can be launched via the provided Docker Compose file.

## Requirements

- Go 1.26 or later
- Docker with the Compose plugin

## Launching the stack

```bash
docker compose up -d
```

This starts PostgreSQL with the schema and seed data already applied, as well as the `ads` api.

Ports published on your machine: the API on `8080`, PostgreSQL on `5432` and the users service on `8082`. The rest of this document uses these; if one is taken, see the note at the end of the Demo section.

## Model

There are 2 entities in this sample:
- ad (title, price, etc...)
- user (id and nickname only)

## API

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| `GET` | `/ads` | no | One page of ads, newest first, each with its `owner` (id and nickname). Filters: `title`, `user_id`, `min_price_cents`, `max_price_cents`. Paging: `limit` (1-100, default 20) and `cursor` (the `next_cursor` of the previous page) |
| `GET` | `/ads/{id}` | no | One ad, with its `owner` (id and nickname) |
| `POST` | `/ads` | yes | Create an ad (`201`, with a `Location` header and the places left). At most 5 ads by hand per rolling 24 hours by default (both numbers are configurable), then `429` with `Retry-After` |
| `DELETE` | `/ads/{id}` | yes | Delete an ad, owner only. A soft delete: the ad is moved to an archive table, not erased |
| `POST` | `/ads/import` | yes | Import up to 1000 ads, all or none. Send an `Idempotency-Key` header to make a retry safe |
| `GET` | `/ready`, `/health` | no | Readiness (checks the database) and liveness |

The contract, with every status code, is in [ads/internal/cmd/ads-api/specs/openapi.yaml](ads/internal/cmd/ads-api/specs/openapi.yaml). Errors are `application/problem+json` with a stable `code` and the `request_id` to quote.

```bash
curl -s 'http://localhost:8080/ads?limit=2'                       # first page, with next_cursor
curl -s http://localhost:8080/ads/2                               # one ad, with its owner

curl -s -X POST http://localhost:8080/ads \
  -H 'Authorization: 00000000-0000-0000-0000-000000000001' \
  -d '{"title":"Mountain bike","price_cents":12000,"photo_url":"https://example.com/photos/bike.jpg"}'
```

## Authentication

The `Authorization` header carries the user id, a UUID, in plain text. The user must exist in the users service.

```
Authorization: 00000000-0000-0000-0000-000000000001
```

## Working with it

```bash
make up                  # PostgreSQL, the users service and the API (docker compose)
make down                # stop and remove the containers
make logs                # follow the API logs (JSON, one line per request, with its request id)
make test                # unit tests
make test-integration    # tests that need the real PostgreSQL started by `make up`
make test-e2e            # the API called over HTTP, on that PostgreSQL
make check               # format, vet and the unit tests with the race detector
make lint                # golangci-lint (through Docker, the version CI uses)
make demo                # a guided tour of every feature against the running stack
```

## Tests

| Level | What it proves | Command | Needs |
|---|---|---|---|
| **Unit** | Business rules, handlers (status codes, headers, error bodies), SQL generation, cache, configuration: each layer on its own, the others mocked | `make test` (`make race` adds the race detector) | nothing |
| **Integration** | What depends on a real database: an import is all or nothing, idempotency under concurrency, the quota under simultaneous requests, the rolling window | `make test-integration` | `make up` |
| **End to end** | The API as a client sees it, in one scenario through every endpoint: real router, use cases, PostgreSQL and users client (the users service is a stand-in) | `make test-e2e` | `make up` |

```bash
go test -cover ./...     # coverage per package
```

The end-to-end scenario prints what each step does and proves, which makes it readable as a demonstration:

```bash
TEST_DATABASE_URL='postgres://ads:ads@localhost:5432/ads?sslmode=disable' \
  go test -tags e2e -v -run TestAdsServiceScenario ./ads/internal/cmd/ads-api/
```

The integration and end-to-end tests are skipped when `TEST_DATABASE_URL` is not set; the `Makefile` sets it to the compose database. If your database is published on another port, pass it: `make test-e2e TEST_DATABASE_URL='postgres://ads:ads@localhost:<port>/ads?sslmode=disable'`. The tests create their own users and delete what they create, so they can run on a database that has data in it. CI runs all three levels, the linter and an image build.

## Demo

```bash
make up
make demo                                           # the API on port 8080
BASE_URL=http://localhost:<port> ./scripts/demo.sh  # if the API is published on another port
```

The script goes through: readiness, a page and the next one by cursor, an ad with its owner, creation (`Location`, places left), the errors (invalid fields reported together, bad identity, unknown user, body over 1 MiB), deletion by the owner only, the all-or-nothing import and its safe retry, and the quota (ads up to the limit, the next one is refused with when to come back, an import still works, a delete gives a place back). It deletes what it created, even when it stops on an error, so it can be run again at once (the deleted ads stay in the archive table `deleted_ads`).

Seed users of the users service (`GET http://localhost:8082/v1/users` with compose): `alice` is `…0001`, `bob` is `…0002`, `carol` is `…0003`; the demo also uses `…0010` for the quota.

Handy during a conversation:
- **The contract:** load [openapi.yaml](ads/internal/cmd/ads-api/specs/openapi.yaml) in any Swagger UI; every error has its own example.
- **The data:** connect a SQL client to `localhost:5432`, database, user and password `ads`. Look at `ads` (the `source` column tells `manual` from `import`) and `ad_imports` (the idempotency keys, purged after 7 days).
- **What the service sees:** `make logs` while running the demo; the `request_id` of an error body is on the matching log line.

If a port is taken (8080, 5432 and 8082 are published), change the left side of the mapping in a compose override, then pass `BASE_URL` to the demo and `TEST_DATABASE_URL` to the tests as above.

## Configuration

Environment variables, all optional. An invalid value stops the start with a message naming it.

| Variable | Default | Meaning |
|---|---|---|
| `HTTP_ADDR` | `:8080` | Listen address |
| `DATABASE_URL` | the compose database | PostgreSQL connection string |
| `DB_MAX_OPEN_CONNS` | `10` | Size of the connection pool |
| `IDENTITY_URL` | `http://localhost:8081` | Users service: the port it listens on when run on its own. In compose the API reaches it at `http://users-api:8081`, and your machine at `localhost:8082` |
| `IDENTITY_TIMEOUT` | `500ms` | Bound on a call to the users service |
| `IDENTITY_CACHE_TTL` | `1m` | How long a nickname is cached, `0s` disables the cache |
| `SHUTDOWN_DELAY` | `0s` | Time spent "not ready" before closing connections, a few seconds behind a load balancer |
| `PUBLICATION_QUOTA_LIMIT` | `5` | How many ads a user can publish by hand in the window, at least 1 |
| `PUBLICATION_QUOTA_WINDOW` | `24h` | The rolling period that limit applies to, at least `1m` |

## Decisions

Every choice, the alternatives and what each costs: [docs/DECISIONS.md](docs/DECISIONS.md).
