# Technical decisions

This document explains the main technical decisions of the project: what was chosen, why, and what it costs. The sections follow the order in which the work was done.

## Contents

1. [Task 1: fixing the read of an ad by id](#task-1-fixing-the-read-of-an-ad-by-id)
2. [Errors and validation](#errors-and-validation)
3. [Task 2: deleting an ad, owner only](#task-2-deleting-an-ad-owner-only)
4. [Task 3: the owner's username on every ad](#task-3-the-owners-username-on-every-ad)
5. [Reads: pagination, indexes and HTTP caching](#reads-pagination-indexes-and-http-caching)
6. [Task 5: bulk import, all or nothing and safe to retry](#task-5-bulk-import-all-or-nothing-and-safe-to-retry)
7. [Task 6: limiting the ads published by hand](#task-6-limiting-the-ads-published-by-hand)
8. [Operations: why a `/ready` endpoint](#operations-why-a-ready-endpoint)
9. [Task 4: renaming `price_cents` to a float `price` (a decision, no code)](#task-4-renaming-price_cents-to-a-float-price-a-decision-no-code)

## Task 1: fixing the read of an ad by id

The use case passed the literal `0` to the DAO, so every read answered 404. Its tests stubbed the id with `mock.Anything` and could not see it: they now assert the exact id.

## Errors and validation

- **Errors are `application/problem+json`** (RFC 9457, "Problem Details for HTTP APIs"): the status, a stable `code`, a sentence for a person (`detail`), the `request_id`, and for invalid input the list of invalid fields. An unexpected failure is logged with its cause and answered with a generic 500, so nothing internal leaks.

  ```json
  { "title": "Unprocessable Entity", "status": 422, "code": "invalid_input",
    "detail": "some fields are invalid", "request_id": "9c2e4a7b1d3f5a6c",
    "errors": [ { "field": "price_cents", "message": "must not be negative" } ] }
  ```

  **The parts of an error**

  | Part | Meaning | Present | Example |
  |---|---|---|---|
  | `title`, `status` | The HTTP status, as text and as a number (standard) | Always | `Unprocessable Entity`, `422` |
  | `code` | A stable identifier that clients switch on (extension) | Always | `invalid_input`, `quota_exceeded` |
  | `detail` | One sentence about this error, for a person (standard). For most errors it is the only explanation | Always | `some fields are invalid` |
  | `errors[]` | The invalid fields, each with its reason, so a form shows every mistake at once; an import prefixes the position of the ad (extension) | Only for `invalid_input` | `price_cents: must not be negative`, `ads[1].price_cents` |
  | `request_id` | The id to quote when reporting a problem; also in the `X-Request-ID` header and on every log line of the request (extension) | Always | `9c2e4a7b1d3f5a6c` |
  | `type`, `instance` | Optional in the standard, left out: the `code` does the job of `type`, and a documentation URL per error would have no reader | Never | |

  **Two approaches.** Approach 1 is the minimal body `{ "code": 422, "message": "..." }`, in which `code` repeats the HTTP status and the message is the text chosen by the code that raised the error. Approach 2, chosen, is RFC 9457 with a stable `code`. Where approach 1 breaks:

  | | Approach 1: `{ code, message }` | Approach 2: RFC 9457 (chosen) |
  |---|---|---|
  | Telling two errors apart | **Breaks when a message is reworded**, even to fix a typo: the only way to tell two errors with the same status apart is the text, so every client that matches it changes behaviour | The stable `code` (`quota_exceeded`, `ad_not_found`) is the contract; `detail` can be corrected freely |
  | Invalid input | **One message, so one mistake per submit**: a form cannot show every wrong field at once | `errors[]` names every invalid field at once, with the position of the ad in an import (`ads[1].price_cents`) |
  | Understood by | Its own clients only | Any client or gateway that knows the standard |

**What is validated**

| Input | Rule | Answer | Why |
|---|---|---|---|
| `Authorization` header | a UUID | 401 `invalid_credentials` | The column is `uuid`; anything else only failed inside PostgreSQL, as a 500 |
| Request body | one JSON object, no unknown field, at most 1 MiB | 400 `invalid_body`, 413 | A mistyped field name must not be ignored silently; one size limit bounds every field at once |
| `price_cents` | not negative | 422 `invalid_input` | A negative price is a mistake in the data |
| `photo_url` | an absolute http or https URL | 422 `invalid_input` | Clients render it, so `javascript:` URLs must not be stored |
| Import | at most 1000 ads | 422 `invalid_input` | Bounds the time a transaction stays open |
| Path and query | `adID` an integer, `limit` 1 to 100, prices integers, `user_id` a UUID, `cursor` as it was given | 400 `invalid_query`, `invalid_ad_id` | Otherwise a database error, or a silently different search |
| `Idempotency-Key` | 1 to 128 visible ASCII characters | 400 `invalid_idempotency_key` | It is stored and compared |

**Where.** The shape of a request (types, formats, limits) is checked in the HTTP layer and answers 400. The rules about the data live in the domain and answer 422, so that they apply the same way to one ad and to each ad of an import. A `400` means the request cannot be understood, a `401` a missing or unknown identity, a `422` a well-formed request that breaks a rule.

**Two layers, two jobs.** The same rules are enforced twice, on purpose:

| Layer | Job | Why |
|---|---|---|
| Validation in the API, before the database | Refuse a bad request early, and say what is wrong | It costs no database work (the pool has only 10 connections); the caller reads which field is wrong instead of a generic database error; the rules are plain functions that are easy to test |
| `CHECK` constraints in the database (migration 007) | Keep the stored data valid, whoever writes it | Another service, a script or a future endpoint cannot store a negative price or an unsafe photo URL |

The API gives a good answer; the constraint gives the guarantee.

## Task 2: deleting an ad, owner only

`DELETE /ads/{id}` can be done by the owner of the ad only.

| Case | Answer | Why |
|---|---|---|
| The caller owns the ad | `204` | The ad is deleted |
| The ad belongs to someone else | `403 forbidden` | The caller is known, but not allowed |
| No ad has this id | `404 ad_not_found` | Nothing to delete |

- **Load, compare, delete.** The use case reads the ad, compares its owner with the caller, then deletes by id. Ownership never changes once an ad exists, so the two statements cannot race; if the ad disappears in between, the delete answers `404`.
- **Soft delete: a deleted ad is kept, not erased.** The delete moves the row into `deleted_ads`, a table with the columns of `ads` plus `deletion_date`. Removing the row from `ads` and creating the new row in `deleted_ads` is **transactional**, so both happen or neither does, and an ad is never lost without its record.
- **No check that the user still exists.** Ownership already authorises the deletion. Checking the users service would make it impossible to delete the ads of a user who was removed, or any ad while the users service is down.

**Soft delete: why a table for deleted ads, and not a `deleted_at` column on `ads`**

| Option | Verdict |
|---|---|
| A `deleted_at` column on `ads` | Every read must filter it, and one query that forgets it shows deleted ads. Deleted rows stay in every index and in the table that serves the heavy read traffic, and their content stays in the live table |
| **A `deleted_ads` table (chosen)** | `ads` holds live ads only, so reads, indexes, pagination and the quota are unchanged. A deleted ad still gives its place back, because the quota counts the rows of `ads`. The archive can have its own retention |

The archive is there for audit and for restoring an ad if needed.

## Task 3: the owner's username on every ad

`GET /ads/{id}` and `GET /ads` return an `owner` object for each ad, with the owner's `id` and `nickname`, the nickname being taken from the users service.

| Decision | What | Why |
|---|---|---|
| An `owner` object, not a flat field | The nickname comes in `owner: { id, nickname }`. `user_id` stays, so clients that read it keep working | What describes the owner stays together and can grow (an avatar, a rating) without adding flat fields to the ad. The task asks for a username field; an object is a deliberate step beyond it. The cost is the id appearing twice and a slightly larger ad |
| A port and an adapter | The use case depends on a one-method interface, `UserDirectory`. An adapter calls the provided `users/pkg` client and turns its "not found" into the domain's own error | Nothing above the adapter knows how the users service is reached, and use cases are tested with a fake |
| The nickname is a complement | If the owner is unknown, or the users service is slow or down, the ad is returned with the owner's `id` and without a `nickname` | A failing nickname must not turn a working read into a 500 |
| One shape for both reads | The list carries `owner` in the same shape as a single ad (one response type) | A client reads an ad the same way everywhere |
| A cache | 1 minute per nickname, at most 10 s for "unknown user", failures never cached, at most 10 000 entries; concurrent requests for one owner share a single call (`singleflight`) | Reads dominate. A nickname can be one minute stale, which is acceptable for a display name |
| A timeout | 500 ms towards the users service | Bounds the wait a slow users service can cause |
| One lookup per owner on a list | Each distinct owner of a page is looked up once, concurrently | A page of 20 ads with 5 owners makes at most 5 lookups, usually none, instead of one call per ad |
| Creating or importing verifies the owner | After the local validation, and once per import. It fails closed: an unknown owner is `401`; if the users service cannot answer, nothing is created and the answer is `503` | Publishing for an owner nobody could verify is worse than a retry |

**A change of the contract, kept backward compatible.** The `owner` object is new in the responses of `GET /ads` and `GET /ads/{id}`, and `user_id` is deprecated in its favour. Nothing is removed at once, because installed mobile apps and other consumers read `user_id` and cannot all change on the day of the release.

| Step | What happens | `user_id` |
|---|---|---|
| 1. Expand (this change) | `owner` is added | Kept |
| 2. Deprecate | Every consumer (the web front end, the mobile apps, any other service) is informed of the new contract through the updated OpenAPI spec, where `user_id` is marked `deprecated`, and a removal date is agreed with them | Kept, deprecated |
| 3. Contract | After that date, once the consumers have moved to `owner.id`, `user_id` is deleted | Removed |

The service cannot see who reads a field of its responses, so the removal date comes from the owners of the clients, not from usage figures.

**The N+1 problem on the list.** A list that asked the users service for the owner of each ad would make one call for every ad on top of the one query for the ads: 1 + 20 for a page of 20, which is the "N+1" problem. Adding `username` to the list does not do that here:

| Rule | Effect |
|---|---|
| One lookup per **distinct** owner of a page | 20 ads with 5 different owners need 5 lookups, not 20; the nickname is then put on every ad of that owner |
| The lookups run **concurrently** (at most 8 at a time) | The calls are made at the same time instead of one after another, so the page waits for the slowest call, not for the sum. For illustration, with 40 ms per call: 5 calls in sequence take about 200 ms, at the same time about 40 ms |
| A nickname already looked up is **in the cache** | No call at all for it during its lifetime (1 minute). For most pages every owner is already there, so the page makes no call: 5 lookups is the worst case, for example just after a start |

**Why a cache, and this one.** A nickname is a display name: it rarely changes, and reads are most of the traffic.

| Option | Verdict |
|---|---|
| No cache: ask the users service on every read | Every read waits for a network call, the load on the users service grows with our read traffic, and its outages become ours |
| **In-process cache with a lifetime (chosen)** | No new infrastructure and no synchronisation; a nickname can be one minute stale, which is acceptable for a display name. Each instance keeps its own copy |
| Shared cache (Redis) | Survives restarts and is shared between instances, but it is one more system to run (deployment, monitoring, a network hop on every read, a new way to fail) for data that is cheap to fetch again. A lookup in it is also a network call, like the one the cache is there to avoid |
| Copy the users into the ads database | Needs synchronisation, and makes the ads service the owner of data that belongs to the users service |

**Limits of the in-process cache**

| Limit | Effect | Why it is acceptable |
|---|---|---|
| Each instance has its own copy | With several instances, the users service sees one lookup per instance and per owner each minute | A few extra calls |
| A restart empties it | The first reads ask the users service again | The calls are cheap |
| At most 10 000 entries | Memory stays bounded | An entry is a short nickname, so the cost is small |

A shared cache (Redis) becomes worth it when many instances load the users service with duplicate lookups, when a restart with an empty cache hurts, or when a change must show everywhere at once. The switch is one new implementation of `UserDirectory`, with no change to the use cases.

**How the cache behaves**

| Case | Behaviour | Why |
|---|---|---|
| A nickname | Kept 1 minute | It rarely changes |
| "Unknown user" | Kept 10 s at most, but **ignored when creating or importing ads** | A read only loses a nickname; a write must not refuse a user who has just signed up |
| A failure of the users service | Never kept | A short outage is forgotten as soon as it ends |
| Concurrent requests for one owner | Share a single call | No burst of calls when the cache is empty |

**Left out: a circuit breaker** (it stops calling a service that keeps failing)

| Question | Answer |
|---|---|
| What limits the damage today? | A call is cut after 500 ms. A read still succeeds, only without the `nickname`; creating an ad fails with `503` after the same wait |
| What does it cost while the users service is down? | A request for an owner that is not in the cache waits up to 500 ms; an owner in the cache costs nothing |
| Why not add one? | It would fail at once instead of waiting, but it adds state and settings. It is the first thing to add if the users service proves unreliable |

## Reads: pagination, indexes and HTTP caching

Reads far outnumber writes, so most of the performance work is on the read path. The list used to return every ad, unordered.

| Problem | Choice | Why |
|---|---|---|
| An unbounded, unordered list | **Keyset pagination**, newest first, with an opaque cursor `(created_at, id)`. `limit` 1 to 100, default 20 | `OFFSET` reads and drops every skipped row; a cursor goes straight to its place. The id breaks ties between ads created together |
| Is there a next page? | The query asks for one row more than `limit` | No `COUNT` of the whole table |
| Slow filters | Three indexes: on `(created_at, id)`, on `(user_id, created_at, id)`, and a trigram index on the title | Without them each query scans the table (measured below) |
| Search text | `%` and `_` are escaped, and values travel as query arguments | User text is never SQL, and never a wildcard |
| Repeated reads | `Cache-Control: public, max-age=15` on the two GET endpoints | A browser or CDN answers without reaching the service |

**The HTTP cache.** `Cache-Control: max-age=15` lets browsers and CDNs reuse an answer for 15 s, so repeated reads never reach the service. The cost is a stale window: an ad deleted at second 5 can still be served until second 15. Writes are never cached.

| Option | Deleted ad disappears | Cost |
|---|---|---|
| **`max-age=15` (chosen)** | within 15 s | None |
| `no-cache` with an `ETag` | at once | Every read reaches the service, and the tag has to be computed |
| `no-store` | at once | No saving on reads |

A stale ad for a few seconds harms nobody. If an immediate takedown is ever required, `no-cache` with an `ETag` on `GET /ads/{id}` only is a local change.

**Indexes, and what `EXPLAIN (ANALYZE)` shows.** On 100 105 ads, each statement run three times, best time kept. "Before" is the plan without the index (index scans disabled) or the template's own query shape.

| Search | Index added | Plan before → after | Before | After |
|---|---|---|---|---|
| Newest ads, first page | `ads_created_at_id_idx` on `(created_at DESC, id DESC)`, migration 003 | Parallel Seq Scan and sort → Index Scan | 28.9 ms | **0.07 ms** |
| The 2 500th page | the same index | `OFFSET`: Index Scan that reads and drops 50 000 rows → cursor: Index Scan that starts at the cursor | 15.1 ms | **0.12 ms** |
| One owner's ads (5 ads among 100 105) | `ads_user_created_at_id_idx` on `(user_id, created_at DESC, id DESC)`, migration 007 | The template compared `user_id::text`, which hides the column from the owner index, so the query read the ads in date order and checked each owner → comparing `user_id = ...::uuid` uses the owner index and goes straight to the owner's ads | 29.8 ms | **0.14 ms** |
| Title contains a text | `ads_title_trgm_idx`, a trigram GIN index on `title`, migration 007 | Seq Scan → Bitmap Index Scan | 77.1 ms | **0.48 ms** |

**Creating the indexes on a live table.** They are built with `CREATE INDEX CONCURRENTLY`, so ads can still be published and deleted while they build; a plain `CREATE INDEX` blocks every write on `ads` until it ends. The price: it cannot run inside a transaction, and a failed build leaves an invalid index that `IF NOT EXISTS` would keep, so the migration says to drop it with `DROP INDEX CONCURRENTLY` and run the file again.

**Why a trigram index for the title.** It splits every title into 3-letter pieces (`bike` gives `bik` and `ike`) and records which rows contain each piece, so a search finds its rows without reading the table. A normal index keeps titles sorted, which only helps a title that **starts** with the text (`LIKE 'bike%'`). The search here is "contains" (`ILIKE '%bike%'`), which a sorted list cannot answer, so the table would be read in full. The cost is disk space and slightly slower inserts, and a search of one or two letters cannot use it.

**Under load.** Measured once, to check that no read is slow when many clients ask at the same time.

- **Given** 100 100 ads in PostgreSQL, and the API running in Docker on a laptop that also runs the database and the load generator.
- **When** 32 clients send requests at once, each sending the next one as soon as it has its answer, for 10 seconds per endpoint:
  ```bash
  docker run --rm --network host williamyeh/hey -z 10s -c 32 "http://localhost:8080/ads?limit=20"
  ```
- **Then**

| Endpoint | Responses / second | Typical response | 99 of 100 within |
|---|---:|---:|---:|
| `GET /ads?limit=20` | 9 700 | 2.8 ms | 13 ms |
| `GET /ads/{id}` | 14 700 | 1.7 ms | 15 ms |
| `GET /ads?title=...` (1) | 8 900 – 10 900 | 2.5 – 2.9 ms | not recorded |

(1) Five runs of 2 seconds, hence a range.

Everything shares one machine, so the figures show the cost of the service, not a production capacity.

## Task 5: bulk import, all or nothing and safe to retry

**The bug.** The import stored ads one by one, each insert committing on its own, and recorded nothing. A failure halfway left some ads stored, and the retry created them again.

**Why an idempotency key.** A client that sends an import and gets no answer (a timeout, a dropped connection) cannot know whether it was done, so it retries. Nothing tells the service that the second request is the same import. Making the import atomic is not enough: if the first attempt succeeded and only the answer was lost, the retry stores every ad a second time.

| Option | Result | Verdict |
|---|---|---|
| Atomic import only | A retry after a lost response duplicates every ad | Fixes half of the problem |
| Deduplicate by content | Two identical ads are legitimate, so real ads would be dropped | Rejected |
| **An `Idempotency-Key` header (chosen)** | The caller names the import; the same key means the same import | The usual answer to this problem |

**How it works**
1. **All or nothing:** one transaction and one multi-row `INSERT` (also one round trip instead of N). A failure stores nothing, so a retry starts clean. At most 1000 ads per import.
2. **Recognising a retry:** the key is recorded in the **same transaction** as the ads, with a SHA-256 fingerprint of the ads. The same key with the same ads returns the original ids (`Idempotent-Replayed: true`); the same key with other ads is `422 idempotency_key_reused`. Two simultaneous requests with one key are serialised by PostgreSQL (`INSERT ... ON CONFLICT` waits for the first transaction), so exactly one imports.

| Choice | Why |
|---|---|
| The key is **optional** | Callers that send none keep working. Without a key the import is still atomic, but a retry after a lost response is not safe |
| The owner is verified **before** the transaction | A transaction that waits on the network holds its locks and a connection |
| Keys expire after 7 days | Without it `ad_imports` would grow forever (one row per import, with up to 1000 ids). An expired key of the request is deleted when it is reserved, so the 7 days are exact; the service also purges all expired keys at start and every hour, in batches of 1000 so no lock is held long. Several instances can run it: deleting twice is harmless. A client must not retry after that delay |

## Task 6: limiting the ads published by hand

**The rule.** A user publishes at most 5 ads by hand (`POST /ads`) in any rolling 24 hours counted back from now, by default. The next one is refused with `429`, `Retry-After` and a sentence saying when to come back ("you can publish again in 3 hours 12 minutes"). The bulk import is a separate process: its ads do not count, and being at the limit never blocks an import.

**The numbers are settings, with these defaults.** The limit and the window are not hard-coded: `PUBLICATION_QUOTA_LIMIT` (default `5`, at least 1) and `PUBLICATION_QUOTA_WINDOW` (default `24h`, at least `1m`) choose them for a deployment.

| Choice | Why |
|---|---|
| Settings, not constants | The business can change the rule, for a test market or for a bad week of spam, with a restart and without a release |
| The rule decides, the use case orchestrates | The domain value `PublicationQuota {Limit, Window}` has a method `Admit` that says whether one more ad may be published, with no database. The use case only locks, counts, asks `Admit`, inserts and commits. So the decision is tested in one place without mocks, and every test can use another quota |
| Validated at start | A limit below 1 or a window below a minute stops the start with a message naming the setting, like every other setting |
| The responses say the real numbers | `RateLimit-Limit` and the `429` sentence come from the quota in force, so a client never reads a number that is not the service's |
| One quota for all users | A different quota per user (a premium account, for instance) would need the user in the rule: a later step, not needed now |

**What counts.** The ads that exist and were published by hand: each ad carries a `source` (`manual` or `import`), and the quota counts the `manual` ones created in the window. So the choices below follow from one definition, with no second table to keep in sync:

| Behaviour | Why |
|---|---|
| **Deleting an ad gives its place back** | The ad is gone, so it is no longer counted. A user who publishes by mistake can delete and publish the right ad. A strict "publications ever made" count was rejected as unfriendly; cycling publish and delete is a request-rate problem for a gateway, and deleted ads show nothing. |
| **A failed or invalid creation costs nothing** | Validation comes before the quota, and the quota check and the insert are one transaction: a failed insert rolls both back. |
| **Imports are exempt** | Tagged `import`, they are not counted, and the import code does not look at the quota. |
| **Users see where they stand** | `RateLimit-Limit`, `RateLimit-Remaining` and `RateLimit-Reset` on every creation, so a screen can show "3 ads left" before the wall. |

**Concurrency, the real difficulty.** Counting and then inserting is a race. Take a user who has 4 ads, with the default limit of 5, and sends two requests at the same time:

| | Without a lock | With a lock on the owner (what the code does) |
|---|---|---|
| Request A | counts 4, inserts | takes the lock, counts 4, inserts its ad (the 5th), commits |
| Request B | counts 4 (A has not committed yet), inserts | waits for the lock; once A has committed it counts 5, and is refused with `429` |
| Result | **6 ads**, above the limit | **5 ads** |

The lock is a PostgreSQL advisory lock on the owner (`pg_advisory_xact_lock`), taken at the start of the creation transaction:
- **Only that owner's requests wait.** Other users are not slowed.
- **It cannot be left behind.** It is released at commit or rollback, even if the request fails.

**Proof.** On a real PostgreSQL, 20 simultaneous requests from one user give exactly 5 ads, and this was repeated 40 times. The same test **without** the lock created up to 13 ads for a limit of 5, which shows that the test can fail and does detect the race.

**Cost**

| What | Detail |
|---|---|
| Time | 1.6 ms (typical, median) per creation and 1.0 ms for a refusal, over HTTP on a laptop |
| The count | Reads a partial index `(user_id, created_at) WHERE source = 'manual'`: a handful of entries, however many ads the user imported |
| The new `source` column | Instant on PostgreSQL 11 and later (constant default); existing ads count as manual |
| The owner check | Done before the transaction, never inside it |

**Options rejected**

| Option | Why not |
|---|---|
| A counter in memory or in Redis | Lost on restart, wrong with several instances, and a new system to run |
| `SERIALIZABLE` transactions with retries | Correct, but a retry loop to do what a lock does simply |
| A token bucket | It smooths a rate, and the rule is "a limit in any rolling window" |

## Operations: why a `/ready` endpoint

`/health` only says that the process runs. If the database goes down, the process still runs, so `/health` stays green and the load balancer keeps sending requests that all fail.

| Probe | Question | When it fails |
|---|---|---|
| `/health` | Is the process alive? | Restart it |
| **`/ready`** (added) | Can it serve requests now? The database answers, and the service is not shutting down | Stop sending it traffic, and do not restart it: restarting cannot fix a database |

It also makes shutdown clean. On SIGTERM `/ready` turns `503` first and the service waits `SHUTDOWN_DELAY`, so the load balancer stops sending traffic before connections close and no request is cut.

## Task 4: renaming `price_cents` to a float `price` (a decision, no code)

**My preference: a backward compatible change. Add `price` next to `price_cents`, mark `price_cents` as deprecated, keep both for a period, and remove the old field later. Do not rename now.**

**Why a rename now can break the existing system.** `price_cents` is part of the public API, and other people's code reads it:

| Who reads `price_cents` | What happens the day it is renamed |
|---|---|
| Mobile apps already installed | They cannot be updated at once (store review, users who never update). The field they read is gone, so prices show empty or wrong, or the app fails |
| Partner or internal integrations | The same, until their owners notice and change them |
| Our own front end | It would have to be deployed at the very same moment as the API; during a rollout one side is always wrong |

A rename is a breaking change: every client must change on the same day, and we do not control that day. With an additive change, each client moves when it is ready.

**Why a float needs care.** A binary float cannot hold most prices exactly: `19.99 * 100` is `1998.9999999999998`, so truncating loses a cent, and a filter `price >= 19.99` could miss an ad that costs exactly 19.99. Money stays **integer cents** in the domain and the database. At the HTTP edge only, `price` would be a two-decimal number built from the cents with integer arithmetic, and read from its exact text, never through a `float64`.

| Option | Verdict |
|---|---|
| **Additive and backward compatible:** add `price` next to `price_cents`, accept either, **mark `price_cents` as deprecated** and remove it after an agreed date | **Preferred.** Nothing breaks |
| A new API version (`/v2`) | Cleaner, but two sets of routes to maintain. Only if more breaking changes are coming |

**The steps of the preferred, backward compatible option**:

| Step | What happens | `price_cents` |
|---|---|---|
| 1. Expand | `price` is added, and either field is accepted on input | Kept |
| 2. Deprecate | `price_cents` is marked `deprecated` in the OpenAPI spec, every consumer (web front end, mobile apps, other services) is informed, and a removal date is agreed with them | Kept, deprecated |
| 3. Contract | After that date, once the consumers have moved to `price`, `price_cents` is deleted | Removed |

**To ask the stakeholders:** which clients read the field and for how long they must keep working. Their answers decide the removal date of `price_cents`.
