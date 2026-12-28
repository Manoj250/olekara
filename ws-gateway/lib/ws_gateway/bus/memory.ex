defmodule WsGateway.Bus.Memory do
  @moduledoc "Follows https://kafka.apache.org/documentation/#design_ha with `acks=all`."

  @behaviour WsGateway.Bus

  use Agent

  def start_link(_options),
    do: Agent.start_link(fn -> %{records: %{}, failing: MapSet.new()} end, name: __MODULE__)

  @impl WsGateway.Bus
  def produce(topic, key, value) do
    Agent.get_and_update(__MODULE__, fn state ->
      if key in state.failing,
        do: {{:error, :timeout}, state},
        else: {:ok, update_in(state.records[{topic, key}], &[value | &1 || []])}
    end)
  end

  @doc "Every write under this key times out from now on."
  def fail(key), do: Agent.update(__MODULE__, &%{&1 | failing: MapSet.put(&1.failing, key)})

  def records(topic, key),
    do: Agent.get(__MODULE__, &Enum.reverse(Map.get(&1.records, {topic, key}, [])))
end
