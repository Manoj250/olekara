defmodule WsGateway.Fanout.Redis do
  @moduledoc "Sharded Pub/Sub on a Redis Cluster, with one subscription per channel and pod."

  @behaviour WsGateway.Fanout

  use Supervisor

  alias __MODULE__.Router

  @subscribers __MODULE__.Subscribers

  def start_link(options), do: Supervisor.start_link(__MODULE__, options, name: __MODULE__)

  # No restarts here: a crash must reach the application, which then closes every socket.
  @impl Supervisor
  def init(options) do
    registry =
      {Registry, keys: :duplicate, name: @subscribers, partitions: System.schedulers_online()}

    Supervisor.init([registry, {Router, options}], strategy: :one_for_all, max_restarts: 0)
  end

  @impl WsGateway.Fanout
  def subscribe(channel) do
    with {:ok, _owner} <- Registry.register(@subscribers, channel, nil),
         do: Router.subscribe(channel)
  end

  @doc false
  def tell(channel, message) do
    Registry.dispatch(@subscribers, channel, fn subscribers ->
      for {pid, nil} <- subscribers, do: send(pid, message)
    end)
  end
end
