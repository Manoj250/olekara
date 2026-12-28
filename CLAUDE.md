# CLAUDE.md

Operating rules for this repo. These are hard constraints, not suggestions.

## 1. Code style

This repo is a showcase. Tools enforce what they can, on every push; review covers the
rest. Run the checks before each commit and never commit a red one.

- **DRY.** Extract duplicated logic the second time it appears, not the third.
- **Minimum lines that stay readable.** Terse > clever. If shrinking it makes it cryptic, stop.
- **No block comments, in any language.** A comment is one line, as short as possible, and
  says *why*. If it needs a second line, rename or restructure until it does not.
  - Allowed: hidden invariants, protocol quirks, upstream bugs, a spec or docs link.
  - Banned: restating code, banners, commented-out code, TODOs (they go in `TODO.csv`).
- **Docstrings follow the same rule.** Write one only when the name and types do not say it.
- **Small functions, early returns, no flag arguments.** One function, one job.
- **One file, one responsibility.** Both extremes are wrong.
  - Too big: it needs "and" to describe it, or passes 400 lines. Split by responsibility,
    never into `part2`, `utils`, `helpers` or `common`.
  - Too split: files that always change together, or one that only makes sense with another
    open. Merge them. A type lives beside the code that uses it, not in `types.go`.
- **No magic numbers.** Every tunable number has a name, comes from config, and has a recorded
  reason: a limit, a calculation, or a load test. Every setting is listed in `docs/settings.md`,
  which `scripts/check-style.sh` checks.
- **Suppressing a check** names that check and gives the reason on the same line.

| Language | Follows | Enforced by |
|---|---|---|
| Go | [Google Go style](https://google.github.io/styleguide/go/) | `golangci-lint` (`.golangci.yml`), `go test -race`, `govulncheck` |
| SQL | [sqlfluff layout rules](https://docs.sqlfluff.com/en/stable/) | `sqlfluff` (`iam/.sqlfluff`); `sqlc` checks every query against the schema |
| Docker | [Docker build best practices](https://docs.docker.com/build/building/best-practices/) | `hadolint`, base images pinned by digest |
| Elixir | [Elixir anti-patterns](https://hexdocs.pm/elixir/what-anti-patterns.html) | `mix format`, warnings as errors, `credo --strict` (`.credo.exs`) |
| APIs | specs first: `contracts/api/` (OpenAPI, AsyncAPI), `contracts/proto/` | `redocly lint`, `buf lint`, generated code must match |
| Shell | [Google shell style](https://google.github.io/styleguide/shellguide.html) | `shellcheck`, `shfmt -i 2`, always `set -euo pipefail` |
| GitHub Actions | actions pinned by commit | `actionlint` |
| All of them | the comment rule, 400 lines a file | `scripts/check-style.sh` |

A new kind of file (Terraform, Python) brings its formatter and
linter in the same commit.

## 2. Safety & correctness

- No unchecked input. Validate at every boundary (HTTP, queue, DB row, config, env).
- No silent failures. Never swallow an error; never `except: pass`; never ignore a returned error.
- No unbounded work: every network/DB/queue call has a timeout; every loop over external data has a cap.
- Resources are closed deterministically (context managers / defer / try-finally).
- Concurrency: no shared mutable state without an explicit lock or a channel/queue. Prefer immutable payloads.
- Secrets come from env/config only. Never in source, never in logs, never in errors.

## 3. Error handling contract

Every error crossing a module boundary is a **typed error with a stable code**.

- Code format: `DOMAIN_REASON` — uppercase snake, e.g. `AUTH_TOKEN_EXPIRED`, `DB_TIMEOUT`, `MSG_TOO_LARGE`.
- Codes live in **one registry file** (`errors/` or equivalent). Adding a code = adding a registry entry. Never invent codes inline.
- Each error carries: `code`, human `message`, optional `cause` (wrapped original), optional `context` dict (no secrets/PII).
- Map codes -> transport status at the edge only (e.g. HTTP 4xx/5xx). Core logic never knows about HTTP.
- **Fail fast on programmer errors** (bad wiring, bad config) — crash loudly at startup.
  **Fail soft on operational errors** (upstream down, timeout) — return a typed error, retry if idempotent.
- Retries: only for idempotent ops, bounded, exponential backoff + jitter. No retry on 4xx-class codes.

## 4. Logging

- Structured logs (key=value / JSON). One event per line. No `print`.
- Every handled error is logged **once**, at the layer that decides what to do with it — not at every frame it passes.
- Required fields on error logs: `code`, `msg`, `component`, `request_id`/`trace_id` when present.
- Levels: `DEBUG` dev detail · `INFO` state transitions · `WARN` degraded but handled · `ERROR` request/op failed · `CRITICAL` process-level.
- Never log secrets, tokens, full payloads, or PII. Redact by default; log IDs and sizes instead.

## 5. Mocks

**No database, broker, cache or cluster ever runs on the laptop**, in Docker or otherwise. Our own services may, against protocol fakes (`e2e/`). Every external dependency **must be mocked**, and the mock must be swappable for the real thing with zero call-site changes. Real adapters and clusters run only on cloud VMs.

Rules:

1. **Interface first.** Define a narrow port/interface (protocol / abstract base / trait) describing only what this project uses. Real adapter and mock adapter both implement it.
2. **Docs-backed fidelity.** Before writing a mock, look up the docs for the *pinned version* of the real dependency. The mock reproduces the real semantics: return shapes, error types, error codes, ordering guarantees, timeout behaviour, idempotency rules. Record the doc URL + version in the mock file header. A mock that is nicer than reality is a bug.
3. **Mocks fail.** They must be able to raise the same typed errors the real thing raises (timeout, conflict, not-found, rate-limit), toggleable in tests.
4. **Wiring by config only.** A service always uses its real clients; tests point them at a protocol fake by address. The one exception is `IDENTITY_STORE=memory|postgres`, which only `iam/config.go` reads. No `if mock:` in business code.
5. **No mocking of our own internal code** in production paths. Internal modules are used directly.
6. A mock lives beside the real adapter (`libs/go/chat/scylla/memory.go`), and a protocol fake in a package named after it (`redisfake`, `scyllafake`). Never inside a test file.

## 6. Tests

- Tests use the **same mocks** as the dev runtime. No parallel bespoke fakes.
- Cover: happy path, each typed error code, boundary/validation failures, timeout/retry behaviour, concurrency where relevant.
- Tests are deterministic: no real clock, no real network, no `sleep` for synchronisation, seeded randomness.
- Arrange-Act-Assert. One behaviour per test. Test names state the behaviour: `test_send_rejects_oversized_payload`.
- One contract suite per port runs against the mock, the real client on a protocol fake, and later the real system on a cloud VM, so swapping is proven, not hoped.
- **Write the test first, from the intended behaviour.** Then break the rule on purpose once and see the test fail. A test that survives the breakage guards nothing.

## 7. Dependencies

- Pin exact versions. Record why each dep exists.
- Prefer stdlib. A dependency must earn its place.
- Look up the docs for the pinned version before using an API. Do not code from memory.

## 8. Workflow

- `TODO.csv` is the work tracker. Every task gets a row before work starts; status updated when it changes.
  Columns: `id,area,task,status,priority,depends_on,notes`
  Status values: `todo | doing | done | blocked`
- **One feature per commit.** No drive-by refactors mixed into feature work.
- **Commit messages are one short line.** No body, no trailers.
- **Commit and push without asking**, to the working branch. Never force-push, and never push to `main` unless told to.
- Do not add docs, changelogs, or formatting passes that were not asked for.

## 9. Architecture

The diagram is in `README.md`.
What every client must do: `docs/client-rules.md`. What can be tuned: `docs/settings.md`.

### Store ownership — a hard rule

**Every top-level folder with a Dockerfile is one service**, named after its job and never its
language. Services are built, deployed and scaled apart. No binary runs two of them, and none
imports another's code: they meet only through `contracts/`.

**A service touches only the stores it owns.** No service reads another service's
database, cache, or tables, however convenient. Cross-service data is fetched
through the owning service's API, so the owner stays free to change its schema,
enforce its own invariants, and invalidate its own caches.

Owners: `iam` → identity store, Postgres (credentials, sessions, chats, members, blocks).
`message-writer` / `receipt-writer` / `api-gateway` → chat store, ScyllaDB (`messages`,
`message_ids`, `chat_heads`, `watermarks`).

### Service-to-service calls carry an API key

**Every endpoint one service exposes to another sits behind an API key**
(`X-Api-Key`, constant-time compared). A private port or a trusted network is a
deployment detail, not an access control, and a comment saying "this would be
internal in production" protects nothing.

`iam` splits its surface: public paths take a user's bearer token, and
everything under `/svc` takes the API key. Two muxes, so moving the service half
onto its own listener later is wiring, not a refactor. A service that starts with
no key configured **panics at startup** rather than serving an open endpoint.

**Every service answers operators on a port of its own** (`contracts/api/ops.yaml`): `/healthz` is
open, `/metrics` needs `METRICS_API_KEY`. The port opens once the service has connected to its stores.
Health never depends on a store: one Kafka outage would otherwise restart every gateway. Errors are
counted by the `code` they are logged or refused with. No label may hold an id or text a client sent.

**Chat management is REST on `iam`:** add, remove, leave, roles, block. The WebSocket carries
only messages, receipts and live events. Each change is published on `user:{user_id}:control`
so pods drop what they cached.

Groups follow WhatsApp's admin rules. The creator is the first admin and cannot be
removed. Admins add, remove, promote and dismiss; `add_policy: members` lets everyone
add. When the last admin leaves, the longest-standing member becomes admin (WhatsApp
picks at random; this is testable). There is no maximum group size, so nothing may load
a whole member list at once.

### Data path direction

The **message data path** is one-way: Elixir → Go over Kafka, Go → Elixir over Redis.
That is a property of the design, not a prohibition. Control-plane calls
(verifying a token, checking membership) are ordinary direct service
calls and are fine.

| Service | Lang | Job |
|---|---|---|
| `ws-gateway` | Elixir | **WebSocket only.** WS termination, token verification, membership check, produce to Kafka, subscribe Redis, deliver to local sockets |
| `api-gateway` | Go | **HTTP only.** Every non-WS API, including bounded backfill (`seq > last_seen`). Produces to Kafka like the WS gateway; never calls it |
| `iam` | Go | **Identity and access.** Signup, login, logout, token issue and rotation, chat membership. Sole owner of the identity store |
| `message-writer` | Go | assign `seq`, publish to Redis, batch-write, ack Kafka **after** flush. Gets the members to notify from `iam`, cached briefly; the notify carries no message body, so a stale entry leaks none |
| `receipt-writer` | Go | coalesce receipts, move watermarks up, publish update |

Two gateways, one rule each: Elixir owns stateful socket concerns (subscription sets, suppression, subscribe-before-fetch); Go owns stateless request/response. They do not call each other — both reach the back end through Kafka.

**Auth is its own service so it is written once.** Any future service needing auth
consumes `iam` rather than reimplementing it.

Tokens are **opaque**, not JWTs. Since a gateway calls `iam` on socket open
anyway, signing buys nothing and costs key distribution and rotation. Only `iam`
can verify a token; it is stored hashed at rest and never logged or returned.

Verification is **per session, not per message**:

1. Login takes `{credentials, device_id, device_name}` and creates a session bound
   to that device. It returns an opaque access token.
2. On a **new WS connection**, the gateway calls `iam` once to exchange the token
   for `{user_id, session_id, device_id}`.
3. For the rest of that session there is no auth call. The pod holds the mapping
   `socket → {user, session, device}` in process memory.

**Logout is a pub/sub event, not a poll.** `iam` marks the session revoked and
publishes to `user:{user_id}:control`. Pods holding a socket for that `session_id`
close it; pods holding other devices' sockets for the same user match nothing and do
nothing. Because sessions are per device, a user can list their logged-in devices and
end any one of them — the others stay live.

Membership is read from `iam`, never from its tables. **`iam` itself caches nothing**: access
is one primary-key lookup, so a removed member has lost access before the call returns. Pods cache
the answer and drop it on the control event.

### Ports (real and mock adapters both implement these)

`MessageStore` · `WatermarkStore` (ScyllaDB) · `IdentityStore` (Postgres) · `Bus` (Kafka) · `Fanout` (Redis) · `Clock`

### Databases — one per kind of load

| Store | Engine | Why |
|---|---|---|
| Chat | **ScyllaDB** | Endless writes, never edited, read one chat at a time. Grows by adding nodes |
| Identity | **Postgres** | Small, needs unique usernames and transactions. **Citus** when one server is not enough |

Not used: YugabyteDB (only ever a stand-in for Citus, which could not be set up on
the laptop) and Elasticsearch (servers never read `payload`, so cannot search it).

**Chat store tables**

| Table | Key | Holds |
|---|---|---|
| `messages` | `((chat_id, bucket), seq DESC)` | the message; `bucket = (seq - 1) / 1000` keeps a partition under ~64 MB at the 64 KB payload cap |
| `message_ids` | `((chat_id, msg_id))` | the `seq` that id was given |
| `chat_heads` | `(chat_id)` | `last_seq` |
| `watermarks` | `((chat_id), user_id)` | `last_delivered_seq`, `last_read_seq` |

ScyllaDB has no unique indexes, no `ON CONFLICT` and no `GREATEST`: a plain insert
silently overwrites. Two rules replace them.

- **Flush order is `messages` → `message_ids` → `chat_heads` → commit Kafka**, each step
  durable before the next. An id found in `message_ids` therefore proves its message is
  stored: skip it, never rewrite it. (Every member sees a message's id, so rewriting
  would let one member replace another's message.) An id not found gets the next
  `seq`, counting on from `last_seq` and past any found id above it. Replay follows log
  order, so a half-finished flush hands out the same `seq` again.
- **`chat_heads` and `watermarks` are written `USING TIMESTAMP <seq>`.** The highest
  timestamp wins, so the value can only go up, without a read or a lock. Every write to
  those columns must do this, one statement per column. Never delete these rows with a
  default timestamp: the tombstone would outrank every later write.

Reads and writes use `LOCAL_QUORUM`.

**Citus shapes the identity schema now**, even on one server: a unique constraint must
include the distribution column. So usernames get their own table keyed by username,
and session lookup is keyed by token hash.

### Test cluster (cloud only) — the minimum that works

| System | Nodes | Why this many |
|---|---|---|
| Kafka | 1 | one broker still has partitions, offsets and redelivery |
| ScyllaDB | 1 | same CQL and timestamp rules as a full cluster |
| Redis | 3 primaries, no replicas | the smallest Redis Cluster; sharding is what we test |
| Postgres | 1 | |

All six fit on one VM (`cluster/compose.yaml`). Tests that need a real store take its address from
a `TEST_*` variable, have `Real` in their name, and are skipped without it. Replication factor and `min.insync.replicas` come from config,
never from code. A test that kills a Kafka or ScyllaDB node uses 3 of that system, for
that run only. Production sizes are decided from load tests, not guessed here.

### Fan-out — sharded Pub/Sub from day one

Classic Pub/Sub repeats every message to every Redis node, so adding nodes adds no
capacity. Sharded Pub/Sub (`SPUBLISH` / `SSUBSCRIBE`, Redis 7+) keeps each channel on
the one shard that owns it.

- **Go:** `rueidis`. `go-redis` misses messages when channels span shards (issue 3133, open).
- **Elixir:** our own client. Redix has no `SSUBSCRIBE`; `redis_client_ex` 0.8.0 has it but
  never reconnects, never follows a moved slot, and reports success before Redis confirms.
  Build on `Redix.Protocol` (encoding) and `Redix.Cluster.hash_slot/1` (routing).

The Elixir client must:

1. Hold one connection per shard per pod, and share one subscription between all local
   sockets on the same channel.
2. Return from `subscribe` only after Redis confirms. Invariant 3 depends on it.
3. Send one `SSUBSCRIBE` per slot; Redis rejects a call that spans slots.
4. Reconnect with backoff and jitter, then resubscribe.
5. Treat an unrequested `sunsubscribe` as "the slot moved": reload the slot map and
   resubscribe on the new owner.
6. Monitor subscribers and unsubscribe when the last local one dies.
7. Report a **gap** after 4 or 5 (invariant 3a).

### Chat kinds

A chat has a `kind`, set at creation and never changed. `iam` returns it with the
membership answer. `CHAT_KINDS` lists the kinds a deployment allows.

`direct` is a `group` of exactly two with no admins; either side can block it.

| | `direct`, `group` | `broadcast` (live streams) |
|---|---|---|
| Kafka topic | `messages` | `broadcast`, so a busy stream cannot delay groups |
| Live delivery | each message at once, no loss | combined frames, loss accepted |
| Receipts, notify, `gap` | on; ticks only up to 50 members | off |
| Access | members only | any logged-in user may watch, and send unless banned |

- All kinds take one path: gateway, Kafka, `message-writer`, Redis, pod. The gateway picks the
  topic by `kind`. The topic is the only marker; records carry no flag.
- `message-writer` reads each topic of `TOPICS` in its own loop with its own consumer. On
  `broadcast` it skips only the notify.
- The pod sends each viewer one combined frame per interval, capped in bytes, and drops the rest
  (`frame.ex`). Slow mode is a second limit per sender, on both gateways.
- A ban stops sending, not watching. The creator cannot be banned.

### Pinned versions

Elixir `1.20.5` · Erlang/OTP `28.5` · Phoenix `1.8.19` · Go `1.27.5`. Every version is checked
against osv.dev before it is pinned.
ScyllaDB `2026.1` (LTS), Kafka, Redis and Postgres servers are pinned in `cluster/compose.yaml`; their client libraries are pinned in `go.mod` and `mix.lock`.
Elixir 1.20 supports OTP 27–29. Re-check the compatibility table before bumping either.

### Load-bearing invariants — breaking any of these corrupts data silently

1. **Single writer per chat_id.** Kafka partitions on `chat_id`; one partition, one consumer instance. Never fan a `chat_id` across partitions or instances — it breaks `seq` monotonicity and every watermark downstream. The `messages` topic starts with 64 partitions. Changing the count moves chats, so drain the topic first. **Every producer uses Kafka's murmur2 partitioner.** `franz-go` does by default; `brod`'s `hash` uses `erlang:phash2`, which sends the same chat to a different partition and creates a second writer.
2. **Ack after flush.** Commit Kafka offsets only after the batch is durably written. Redelivery on crash is expected and is made safe by the `message_ids` lookup and the flush order above. Acking first loses messages permanently and is invisible in happy-path tests. **There is no batch timer:** the consumer flushes whatever one poll returned, up to a configured cap. A lone message is flushed at once, and under load batches grow by themselves, because records pile up during the previous flush.
3. **Subscribe before fetch.** On chat open and on reconnect: `SUBSCRIBE` first, backlog second. Trades a duplicate (dedupable by `seq`) for a loss window (unrecoverable).
3a. **A Redis gap is announced, not repaired, by the pod.** Pub/Sub keeps nothing, so a pod that loses and regains a subscription cannot know which events it missed. It sends a `gap` event on each affected topic (`chat:{id}` or `inbox`), and the client decides when to fetch. Access is not left to the client: the pod re-checks its sessions and open chats with `iam`, batched and with jitter. Otherwise a missed logout or removal stands until the socket closes.
4. **Notify suppression lives in the Elixir pod**, never in Go. The process owning the subscription set makes the drop decision — no presence lookup, no TOCTOU race.
5. **`msg_id` is client-generated**, a UUIDv7 (RFC 9562) stored as `uuid`, never `timeuuid`, which is version 1 (dedup; server cannot tell a retry from a new message). **`seq` is server-generated** (ordering; client cannot know what others sent). Never merge them.
6. **Backfill cursor is the contiguous run, not the max seq.** Max skips a mid-history gap forever.
7. **`PUBLISH` returning 0 subscribers is normal, not an error.** Never requeue it — it loops forever. Only transport errors retry, bounded, then dead-letter.
8. **Delivery is never gated on `PUBLISH` success.** Durability is Kafka + store; Redis is a best-effort accelerator.
9. **Receipts come from the recipient.** A successful publish proves nothing about receipt.
10. **Watermarks only move up** (written `USING TIMESTAMP <seq>`). This is what makes receipts idempotent, out-of-order safe, and loss tolerant — so the receipt path deliberately does *not* need message-path durability. `receipt-writer` caps every receipt at the chat's head, or one forged `seq` would raise a watermark for ever.
11. **A service only touches stores it owns.** Cross-service reads go through the owning service.
12. **Removal is synchronous.** A removed member must lose access before the leave call returns.
13. **Auth is verified once per session**, not per message. A live socket is already authenticated; re-verifying per frame is waste, and skipping the check on connect is a hole.
13a. **A socket never outlives its session, and is the only source of identity.** `user_id` and `device_id` come from the socket; any sent in a frame are ignored. The socket closes when its session expires, and pods re-check live sessions with `iam` in batches every few minutes, in case a logout event was lost. The token travels in Phoenix's `auth_token` header, never in the URL, and `check_origin` stays on.
13b. **HTTP is checked on every request.** `api-gateway` resolves the token each time, by asking `iam`, and asks `iam` about membership on every request for a chat.
14. **Tokens are opaque and verified only by `iam`.** Stored hashed, never logged, never returned after issue.
15. **A session is bound to `(user_id, device_id)`.** Logout targets a session, never a user, unless the caller explicitly asks for all devices. `device_id` is client-generated, like `msg_id` — the server cannot tell a reinstall from a new device.
16. **The pod holding the socket closes it.** Revocation arrives as a `user:{user_id}:control` event; the process owning the connection decides, exactly as with notify suppression.
17. **Session and membership caches are evicted by event, not by TTL alone.** A TTL is a backstop, never the mechanism.
18. **Authorization answers must not leak existence.** `IsMember` returns false for a chat that does not exist and for one the caller is not in, so an outsider cannot probe which chats exist.
19. **A cold device gets the newest window, not the oldest.** With no cursor, backfill starts at `last_seq - limit`, never at zero. Scrolling back uses `before_seq`; forward paging alone can never reach older history.
20. **No service-to-service endpoint is reachable without an API key.** Missing key at startup is a crash, not a warning.
21. **Only an admin may change a chat's membership**, except leaving, or adding when `add_policy` is `members`. Creating a chat always makes you a member of it.
21a. **Membership is confirmed once and cached in the socket process**, not asked per message — that would be a call to `iam` on every send. The revocation event evicts it; the TTL is only a backstop. Reads are stopped by dropping the subscription, writes by clearing the cache. Writes need the backstop more: a lost event on a read means messages seen, on a write it means durable messages posted to a group that removed you.
22. **`msg_id` is validated at the gateway**, where the sender can be told. The consumer validates too, but all it can do is drop.
22a. **Every send gets one reply, to the sender only.** `ok` once Kafka has acknowledged the write with `acks=all`, or `error` with `msg_id`, a `code` and `retryable`. A Kafka timeout is reported as retryable: the write may have landed, and reusing the same `msg_id` makes the retry safe. Recipients are told nothing.
22b. **Sends and receipts are limited per user**, in a fixed window counted in memory by each gateway
   process. Someone connected to N processes gets N allowances: exact counts would cost a Redis
   round trip on every send. `REQUEST_LIMITED` is retryable, and is decided before any call to
   `iam` or Kafka.
22c. **A socket that reads too slowly is killed, not asked.** Events count against a byte limit until
   the socket has written them (`outbox.ex`). A process stuck writing would read a polite close
   last. The client reconnects and fetches, so nothing is lost. Every new event a channel pushes
   must go through `Outbox.push`.
23. **Login is rate limited per username** in a fixed window. A slow hash bounds the cost per guess; only a limit bounds the number of guesses.

### Layout

| Folder | Holds |
|---|---|
| `iam/` `api-gateway/` `message-writer/` `receipt-writer/` | one Go service each: `main.go`, `Dockerfile`, own `go.mod` |
| `ws-gateway/` | the WebSocket service, an Elixir app |
| `contracts/` | `api/` REST and WebSocket specs, `proto/` Kafka and Redis messages |
| `libs/go/` | what Go services share: ports, adapters, errors, HTTP, metrics and startup code |
| `e2e/` | starts every service as its own process, with fake or real stores, and acts as a phone |
| `cluster/` | the test cluster: `compose.yaml` starts it, `test.sh` runs every test that can use it |

`scripts/generate.sh` builds code from the specs and the SQL. Images build from the repo root:
`docker build --file iam/Dockerfile .`

`e2e/` needs Linux, because brod's CRC library does not build on Windows; use WSL or CI.

ScyllaDB's `gocql` fork is installed with a `replace`, which Go does not pass on, so every module
that uses it repeats the line.

Messages between services (Kafka records, Redis events) are **Protobuf**, from one schema
shared by Go and Elixir.

`payload` is opaque bytes end to end. Nothing outside the client may parse it (crypto readiness).

### Deferred / out of scope for v1

E2E encryption, voice/UDP, push notifications.
