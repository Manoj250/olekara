# olekara

[![go](https://github.com/Manoj250/olekara/actions/workflows/go.yml/badge.svg?branch=main)](https://github.com/Manoj250/olekara/actions/workflows/go.yml)
[![ws-gateway](https://github.com/Manoj250/olekara/actions/workflows/ws-gateway.yml/badge.svg?branch=main)](https://github.com/Manoj250/olekara/actions/workflows/ws-gateway.yml)
[![e2e](https://github.com/Manoj250/olekara/actions/workflows/e2e.yml/badge.svg?branch=main)](https://github.com/Manoj250/olekara/actions/workflows/e2e.yml)

Chat back end in Go and Elixir, using Kafka, Redis, ScyllaDB and Postgres.

**Status: in progress.**

## Features

**Messaging**

- Direct chats and groups, with no maximum group size
- Live delivery over WebSocket; sending also works over HTTP
- Message IDs come from the client, so a retry is not stored twice
- Messages in a chat are numbered by the server, and clients sort by that number
- Delivered and read ticks, live in chats of up to 50 members
- Inbox with the last message and unread count of each chat
- Paged history, forwards and backwards
- Payloads up to 64 KB, which the servers do not read

**Groups and blocking**

- Admins add, remove, promote and dismiss members; a group can let all members add
- The creator cannot be removed
- When the last admin leaves, the longest-standing member becomes admin
- A removed member loses access before the remove call returns
- Blocking stops messages both ways in a direct chat

**Broadcast chats**

- For live streams: any logged-in user can watch and send
- Admins ban users from sending
- Messages have their own Kafka topic and writer loop, so a busy stream does not delay groups
- Viewers get new messages in one frame every 250 ms, capped at 8 KB; the rest are in history
- Slow mode: one message per user every 10 seconds
- No ticks, unread counts or notifications

**Accounts**

- One session per device; list them, log out one or all
- Logging out closes that device's WebSocket
- Argon2id password hashes, and a login limit per username
- Common passwords are refused at sign-up
- Opaque access tokens, stored hashed

**Failure handling**

- Kafka offsets are committed after messages are saved, so a crashed writer's batch is processed again
- If Redis is down, messages are still saved and can be read from history
- After a lost Redis connection, clients get a `gap` event telling them to fetch
- Sessions and open chats are rechecked every 3 minutes, in case an event was lost
- Sends and receipts are limited per user
- Clients that read too slowly are disconnected

**Operations**

- Health checks and Prometheus metrics on a separate port
- API key on calls between services
- Limits and timeouts set by [environment variables](docs/settings.md)
- One Dockerfile per service

## Architecture

```mermaid
flowchart LR
  client([Client])
  client <-->|WebSocket| ws[ws-gateway]
  client -->|history, inbox, send| api[api-gateway]
  client -->|accounts, sessions, groups| iam[iam]
  ws --> kafka[[Kafka]]
  api --> kafka
  kafka --> mw[message-writer]
  kafka --> rw[receipt-writer]
  mw --> scylla[(ScyllaDB)]
  rw --> scylla
  scylla --> api
  mw --> redis{{Redis}}
  rw --> redis
  iam --> redis
  redis --> ws
  iam <--> pg[(Postgres)]
```

The other four services also call `iam` to check sessions or chat membership.

| Service | Language | Job |
|---|---|---|
| [`ws-gateway`](ws-gateway) | Elixir | WebSocket connections |
| [`api-gateway`](api-gateway) | Go | history, inbox, sending over HTTP |
| [`iam`](iam) | Go | accounts, sessions, chats, members, blocks, bans |
| [`message-writer`](message-writer) | Go | numbers, publishes and saves messages |
| [`receipt-writer`](receipt-writer) | Go | saves and publishes delivered and read positions |

Steps for one message:

1. `ws-gateway` writes it to Kafka, then replies `ok` to the sender.
2. `message-writer` numbers it and publishes it on Redis.
3. Each `ws-gateway` process with that chat open sends it to its clients.
4. `message-writer` saves it to ScyllaDB, then commits the Kafka offset.

## Running

This starts the five services with Kafka, a three-node Redis Cluster, ScyllaDB, Postgres and
Prometheus. It needs Docker Compose and about 4 GB of free memory.

```sh
export SERVICE_API_KEY=$(openssl rand -hex 32)
export METRICS_API_KEY=$(openssl rand -hex 32)
export POSTGRES_PASSWORD=$(openssl rand -hex 32)
docker compose --file cluster/compose.yaml up --build
```

| Address | Serves |
|---|---|
| `localhost:8080` | `iam` |
| `localhost:8082` | `api-gateway` |
| `localhost:4000` | `ws-gateway` |
| `localhost:9091` | Prometheus |

The Compose file is for testing. It has one Kafka and one ScyllaDB node, and no TLS or passwords on
Kafka, Redis and ScyllaDB.

One copy of each service is enough to start; add copies of any of them to handle more load. The
settings each one needs are in [`docs/settings.md`](docs/settings.md).

`message-writer` handles all chat kinds, with one loop for direct chats and groups and a parallel
one for broadcasts. To run the loops on separate copies, start some with `TOPICS=messages` and some
with `TOPICS=broadcast`.

## Tests

No databases are needed. Tests use protocol fakes for Kafka, Redis and ScyllaDB, and an in-memory
store in place of Postgres.

Requires Go 1.27.5 and the Elixir and Erlang versions in [`.tool-versions`](.tool-versions).

```sh
# one Go service
cd message-writer && go test ./...

# the WebSocket service
cd ws-gateway && mix deps.get && mix test

# all services together, on Linux or WSL
cd ws-gateway && mix deps.get && cd ../e2e && go test -v ./...
```

Run each from the repo root. [`cluster/test.sh`](cluster/test.sh) runs the client tests and the joint
test against real stores. It needs Linux, Docker, Go and Elixir, and deletes the data of an earlier
run first.

## Clients

No client is included. See the [API specs](contracts/api) and the [client rules](docs/client-rules.md).

## Not done yet

- Load tests
- Credentials and TLS for Kafka, Redis and ScyllaDB

All tasks are in [`TODO.csv`](TODO.csv).

## License

[MIT](LICENSE)
