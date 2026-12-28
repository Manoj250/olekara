defmodule WsGateway.Application do
  use Application

  alias WsGateway.{Bus, Endpoint, Fanout, IAM, Limits, Live, Metrics, Ops, Recheck, Session}

  # IAM.HTTP is a plain module; the other adapters run processes.
  @supervised [Bus.Memory, Bus.Kafka, Fanout.Memory, Fanout.Redis, IAM.Memory]

  @impl Application
  def start(_type, _args) do
    adapters = for port <- [:bus, :fanout, :iam], do: Application.fetch_env!(:ws_gateway, port)

    children =
      [{Phoenix.PubSub, name: WsGateway.PubSub}, Live] ++
        for(
          adapter <- adapters,
          adapter in @supervised,
          do: {adapter, Application.get_env(:ws_gateway, adapter, [])}
        ) ++
        [
          {DynamicSupervisor, name: Session.Supervisor},
          {Limits, Application.fetch_env!(:ws_gateway, Limits)},
          {Recheck, Application.fetch_env!(:ws_gateway, Recheck)},
          Endpoint,
          # Last, so that their crash closes no socket.
          Metrics,
          {Ops, Application.fetch_env!(:ws_gateway, Ops)}
        ]

    Supervisor.start_link(children, strategy: :rest_for_one, name: WsGateway.Supervisor)
  end
end
