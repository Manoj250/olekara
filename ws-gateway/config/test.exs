import Config

alias WsGateway.{Bus, Fanout, Frame, IAM, InboxChannel, Limits, Ops, Outbox}

config :ws_gateway, bus: Bus.Memory, fanout: Fanout.Memory, iam: IAM.Memory

config :ws_gateway, WsGateway.Recheck, interval: :timer.hours(1), jitter: 1

config :ws_gateway, Limits, window: :timer.hours(1), sends: 10, broadcast_sends: 2, receipts: 10
config :ws_gateway, Frame, interval: 1, limit: 1024
config :ws_gateway, InboxChannel, known_chats: 2
config :ws_gateway, Outbox, limit: 1024 * 1024

config :ws_gateway, Ops, key: "test", ip: :loopback, port: 0

config :ws_gateway, WsGateway.Endpoint, server: false

config :logger, level: :none
