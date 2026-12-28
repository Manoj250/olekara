defmodule WsGateway.Recheck do
  @moduledoc "Asks iam in batches about every session and open chat, in case an event was lost."

  use GenServer

  alias WsGateway.{Fault, IAM, Live}

  # Limits set by contracts/api/iam-internal.yaml.
  @session_batch 1000
  @chat_batch 100

  def start_link(options), do: GenServer.start_link(__MODULE__, options, name: __MODULE__)

  @doc "Sweeps shortly, at a random moment, so that pods do not all ask at once."
  @spec soon() :: :ok
  def soon, do: GenServer.cast(__MODULE__, :soon)

  @spec sweep() :: :ok
  def sweep do
    batches(Live.sessions(), @session_batch, &IAM.live_sessions/1, fn entries, live ->
      kept = MapSet.new(live)
      for {pid, id} <- entries, id not in kept, do: send(pid, :ended)
    end)

    batches(Live.chats(), @chat_batch, &IAM.access/1, fn entries, answers ->
      for {{pid, _check}, access} <- Enum.zip(entries, answers), do: send(pid, {:access, access})
    end)
  end

  defp batches(entries, size, ask, apply_answers) do
    entries
    |> Enum.chunk_every(size)
    |> Enum.each(fn batch ->
      case ask.(Enum.map(batch, &elem(&1, 1))) do
        {:ok, answers} -> apply_answers.(batch, answers)
        {:error, fault} -> Fault.warn(fault, "recheck skipped a batch")
      end
    end)
  end

  @impl GenServer
  def init(options) do
    state = %{interval: options[:interval], jitter: options[:jitter], early: nil}
    {:ok, schedule(state)}
  end

  @impl GenServer
  def handle_cast(:soon, %{early: nil} = state) do
    {:noreply, %{state | early: Process.send_after(self(), :early, :rand.uniform(state.jitter))}}
  end

  def handle_cast(:soon, state), do: {:noreply, state}

  @impl GenServer
  def handle_info(:early, state) do
    sweep()
    {:noreply, %{state | early: nil}}
  end

  def handle_info(:sweep, state) do
    sweep()
    {:noreply, schedule(state)}
  end

  defp schedule(state) do
    Process.send_after(self(), :sweep, state.interval + :rand.uniform(state.jitter))
    state
  end
end
