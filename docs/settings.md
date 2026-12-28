# Settings

Every service reads its settings from environment variables. A bad value stops the start and is
named in the error. Durations are one number and a unit: `500ms`, `10s`, `3m`, `1h`.

## Limits and timeouts

Defaults marked * are guesses that only a load test can settle.

| Setting | Default | Read by | What it does |
|---|---|---|---|
| `SENDS_PER_WINDOW` | 50 * | both gateways | messages one user may send per window, per process |
| `BROADCAST_SENDS_PER_WINDOW` | 1 | both gateways | slow mode: messages one user may send to broadcasts per window, per process |
| `RECEIPTS_PER_WINDOW` | 300 * | ws-gateway | receipts one user may send per window, per process |
| `LIMIT_WINDOW` | 10s | both gateways | length of that window |
| `BROADCAST_FRAME_INTERVAL` | 250ms * | ws-gateway | how often a viewer gets new broadcast messages |
| `BROADCAST_FRAME_BYTES` | 8192 * | ws-gateway | most a viewer gets each time; the rest is only in history |
| `SOCKET_BACKLOG_BYTES` | 1048576 * | ws-gateway | unread events a socket may hold before it is closed |
| `KNOWN_CHATS_PER_SOCKET` | 1000 | ws-gateway | membership answers one socket remembers for receipts |
| `RECHECK_INTERVAL` | 3m | ws-gateway | how long a lost logout or removal can go unnoticed |
| `RECHECK_JITTER` | 20s | ws-gateway | spreads those checks over pods |
| `TICK_MEMBERS` | 50 | api-gateway, receipt-writer | largest chat with ticks; give both the same value |
| `LOGIN_ATTEMPTS` | 10 | iam | password tries per username per login window |
| `LOGIN_WINDOW` | 15m | iam | length of that window |
| `CLEANUP_INTERVAL` | 1h | iam | how often expired sessions and old login windows are deleted |
| `CLEANUP_BATCH` | 1000 * | iam | rows deleted at once |
| `SESSION_TTL` | 720h | iam | how long a login lasts |
| `HASH_PARALLELISM` | 8 | iam | password hashes at once, at 19 MB each |
| `TOPICS` | messages,broadcast | message-writer | topics to read, each in its own loop |
| `POLL_LIMIT` | 500, 5000 * | message-writer, receipt-writer | records taken from Kafka at once |
| `PARALLELISM` | 16 * | api-gateway, both writers | chats worked on at once |
| `SCYLLA_PARALLELISM` | 32 * | api-gateway, both writers | queries at once per store call |
| `MEMBER_PAGE` | 1000 | message-writer | members fetched at once; 1000 is iam's maximum |
| `MEMBER_PAGES` | 1000 | api-gateway, both writers | member pages kept in memory |
| `MEMBER_TTL` | 10s | api-gateway, both writers | how long a member page is reused |
| `REQUEST_TIMEOUT` | 15s | iam, api-gateway | reading a request, and answering it |
| `KAFKA_PRODUCE_TIMEOUT` | 5s | both gateways | keep it below `REQUEST_TIMEOUT` |
| `KAFKA_SESSION_TIMEOUT` | 10s | both writers | how long a crashed writer's chats wait |
| `SCYLLA_TIMEOUT` | 2s | api-gateway, both writers | one query |
| `DATABASE_TIMEOUT` | 3s | iam | one query |
| `IAM_TIMEOUT` | 2s | all but iam | one call to iam |
| `REDIS_PUBLISH_TIMEOUT` | 1s | iam, both writers | one publish |

## Addresses and keys

| Setting | Default | Read by |
|---|---|---|
| `ADDRESS` | :8080 | iam, api-gateway |
| `INTERNAL_ADDRESS` | :8081 | iam |
| `PORT` | 4000 | ws-gateway |
| `ALLOWED_ORIGINS` | required | ws-gateway |
| `SERVICE_API_KEY` | required | all |
| `OPS_ADDRESS` | :9090 | all; health and metrics |
| `METRICS_API_KEY` | required | all; differs from `SERVICE_API_KEY`, so that Prometheus cannot call iam |
| `IAM_URL` | required | all but iam |
| `KAFKA_BROKERS` | required | all but iam |
| `REDIS_NODES` | required | all but api-gateway |
| `SCYLLA_HOSTS`, `SCYLLA_DATACENTER` | required | api-gateway, both writers |
| `SCYLLA_KEYSPACE` | chat | api-gateway, both writers |
| `DATABASE_URL` | required | iam |
| `IDENTITY_STORE` | postgres | iam; `memory` is for tests |
| `CHAT_KINDS` | direct,group,broadcast | iam; kinds that can be created |

## Fixed on purpose

- **64 KB payload and page sizes:** part of the public API, so clients rely on them.
- **1000 messages per ScyllaDB partition:** changing it makes stored messages unfindable.
- **Password hash cost:** OWASP's minimum.
- **Refused passwords:** the 46,483 of the NCSC's 100,000 most used that have 8 to 64 characters.
  At the default login limit, trying them all on one account takes 48 days.
