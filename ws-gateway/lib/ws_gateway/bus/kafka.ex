defmodule WsGateway.Bus.Kafka do
  @moduledoc "Writes with acks=all, brod's default, and with Kafka's own partitioner."

  @behaviour WsGateway.Bus

  alias WsGateway.Bus.Murmur2

  @topics ["messages", "broadcast", "receipts"]

  def child_spec(options), do: %{id: __MODULE__, start: {__MODULE__, :start_link, [options]}}

  def start_link(options) do
    client = [allow_topic_auto_creation: false]

    with {:ok, pid} <- :brod.start_link_client(options[:brokers], __MODULE__, client),
         :ok <- start_producers(options[:timeout]) do
      {:ok, pid}
    end
  end

  @impl WsGateway.Bus
  def produce(topic, key, value) do
    with {:ok, call} <- :brod.produce(__MODULE__, topic, &partition/4, key, value),
         do: :brod.sync_produce_request(call, timeout())
  end

  defp timeout, do: Application.fetch_env!(:ws_gateway, __MODULE__)[:timeout]

  defp partition(_topic, count, key, _value), do: {:ok, Murmur2.partition(key, count)}

  defp start_producers(timeout) do
    Enum.find_value(@topics, :ok, fn topic ->
      with :ok <- :brod.start_producer(__MODULE__, topic, ack_timeout: timeout), do: nil
    end)
  end
end
