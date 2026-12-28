defmodule WsGateway.Bus do
  @callback produce(topic :: String.t(), key :: String.t(), value :: binary()) ::
              :ok | {:error, term()}

  @doc "Returns only once the record is durable."
  @spec produce(String.t(), String.t(), binary()) :: :ok | {:error, term()}
  def produce(topic, key, value), do: adapter().produce(topic, key, value)

  defp adapter, do: Application.fetch_env!(:ws_gateway, :bus)
end
