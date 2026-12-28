import Config

config :ws_gateway, WsGateway.Endpoint,
  adapter: Bandit.PhoenixAdapter,
  pubsub_server: WsGateway.PubSub

# Its logger would write message payloads.
config :phoenix, json_library: Jason, logger: false

config :logger, level: :info

config :logger, :default_formatter,
  format: "$date $time $level $metadata$message\n",
  metadata: [:code, :component, :session_id, :chat_id]

if config_env() == :test, do: import_config("test.exs")
