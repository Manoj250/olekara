defmodule WsGateway.Limits do
  @moduledoc "Counts what each user sends through this pod, and forgets it when a window ends."

  use GenServer

  alias WsGateway.{Fault, Id}

  @type action :: :sends | :broadcast_sends | :receipts

  def start_link(options) do
    name = Keyword.get(options, :name, __MODULE__)
    GenServer.start_link(__MODULE__, {name, options[:window]}, name: name)
  end

  @spec take(action(), Id.t()) :: :ok | {:error, Fault.t()}
  def take(action, user_id) do
    key = {action, user_id}

    if :ets.update_counter(__MODULE__, key, 1, {key, 0}) <= allowed(action),
      do: :ok,
      else: {:error, Fault.request_limited()}
  end

  @spec allowed(action()) :: pos_integer()
  def allowed(action), do: Application.fetch_env!(:ws_gateway, __MODULE__)[action]

  @spec start_window(atom()) :: true
  def start_window(table \\ __MODULE__), do: :ets.delete_all_objects(table)

  @impl GenServer
  def init({table, window}) do
    :ets.new(table, [:named_table, :public, write_concurrency: :auto])
    {:ok, _timer} = :timer.send_interval(window, :window_ended)
    {:ok, table}
  end

  @impl GenServer
  def handle_info(:window_ended, table) do
    start_window(table)
    {:noreply, table}
  end
end
