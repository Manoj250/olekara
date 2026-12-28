import Config

alias WsGateway.{
  Bus,
  Endpoint,
  Fanout,
  Frame,
  IAM,
  InboxChannel,
  Limits,
  Ops,
  Outbox,
  Recheck,
  Settings
}

if config_env() != :test do
  config :ws_gateway, bus: Bus.Kafka, fanout: Fanout.Redis, iam: IAM.HTTP

  # The sender waits this long for a reply, and may then safely retry.
  config :ws_gateway, Bus.Kafka,
    brokers: Settings.nodes("KAFKA_BROKERS"),
    timeout: Settings.duration("KAFKA_PRODUCE_TIMEOUT", "5s")

  config :ws_gateway, Fanout.Redis, nodes: Settings.nodes("REDIS_NODES")

  # An access check blocks a join, so a slow one must fail fast.
  config :ws_gateway, IAM.HTTP,
    url: Settings.text("IAM_URL"),
    key: Settings.text("SERVICE_API_KEY"),
    timeout: Settings.duration("IAM_TIMEOUT", "2s")

  # A lost logout or removal stands for at most the interval; the jitter spreads out pods.
  config :ws_gateway, Recheck,
    interval: Settings.duration("RECHECK_INTERVAL", "3m"),
    jitter: Settings.duration("RECHECK_JITTER", "20s")

  # Sends: five a second is faster than anyone types. Receipts: a reconnect owes one per chat.
  config :ws_gateway, Limits,
    window: Settings.duration("LIMIT_WINDOW", "10s"),
    sends: Settings.number("SENDS_PER_WINDOW", 50),
    broadcast_sends: Settings.number("BROADCAST_SENDS_PER_WINDOW", 1),
    receipts: Settings.number("RECEIPTS_PER_WINDOW", 300)

  # Four frames a second look live. 8 KB holds about 60 short messages, more than anyone reads.
  config :ws_gateway, Frame,
    interval: Settings.duration("BROADCAST_FRAME_INTERVAL", "250ms"),
    limit: Settings.number("BROADCAST_FRAME_BYTES", 8192)

  # Eight seconds of reading at 1 Mbit/s; past that, a fresh page of history is quicker.
  config :ws_gateway, Outbox, limit: Settings.number("SOCKET_BACKLOG_BYTES", 1024 * 1024)

  # About 40 KB per socket; starting over costs one lookup per chat.
  config :ws_gateway, InboxChannel, known_chats: Settings.number("KNOWN_CHATS_PER_SOCKET", 1000)

  config :ws_gateway,
         Ops,
         [key: Settings.text("METRICS_API_KEY")] ++ Settings.address("OPS_ADDRESS", ":9090")

  config :ws_gateway, Endpoint,
    server: true,
    http: [port: Settings.number("PORT", 4000)],
    check_origin: Settings.list("ALLOWED_ORIGINS")
end
