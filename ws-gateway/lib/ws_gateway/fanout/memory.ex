defmodule WsGateway.Fanout.Memory do
  @moduledoc "Follows https://redis.io/docs/latest/develop/pubsub/#sharded-pubsub"

  @behaviour WsGateway.Fanout

  def child_spec(_options), do: Registry.child_spec(keys: :duplicate, name: __MODULE__)

  @impl WsGateway.Fanout
  def subscribe(channel) do
    with :error <- Registry.meta(__MODULE__, {:failing, channel}),
         {:ok, _owner} <- Registry.register(__MODULE__, channel, nil) do
      :ok
    else
      _failing -> {:error, :timeout}
    end
  end

  @doc "Every subscribe to this channel times out from now on."
  def fail(channel), do: Registry.put_meta(__MODULE__, {:failing, channel}, true)

  def publish(channel, payload), do: tell(channel, {:fanout, channel, payload})

  @doc "Acts as if the connection behind this channel was lost and restored."
  def drop(channel), do: tell(channel, {:gap, channel})

  defp tell(channel, message) do
    Registry.dispatch(__MODULE__, channel, fn subscribers ->
      for {pid, nil} <- subscribers, do: send(pid, message)
    end)
  end
end
