defmodule WsGateway.Fanout.Redis.Slots do
  @moduledoc "Asks a cluster which node owns which slots."

  alias Redix.{Cluster, Protocol}

  @type address :: {host :: String.t(), :inet.port_number()}
  @type t :: [{first :: 0..16_383, last :: 0..16_383, address()}]

  @timeout :timer.seconds(2)

  @doc "Takes the first answer, because any node knows the whole map."
  @spec fetch([address()]) :: {:ok, t()} | :error
  def fetch(nodes), do: Enum.find_value(nodes, :error, &ask/1)

  @spec owner(t(), String.t()) :: address() | nil
  def owner(slots, channel) do
    slot = Cluster.hash_slot(channel)
    Enum.find_value(slots, fn {first, last, node} -> if slot in first..last, do: node end)
  end

  defp ask({host, port}) do
    options = [:binary, active: false]

    case :gen_tcp.connect(String.to_charlist(host), port, options, @timeout) do
      {:ok, socket} ->
        answer = with :ok <- request(socket), do: read(socket, &Protocol.parse/1)
        :gen_tcp.close(socket)
        parse(answer, host)

      {:error, _reason} ->
        nil
    end
  end

  defp request(socket), do: :gen_tcp.send(socket, Protocol.pack(["CLUSTER", "SLOTS"]))

  defp read(socket, parse) do
    with {:ok, data} <- :gen_tcp.recv(socket, 0, @timeout) do
      case parse.(data) do
        {:ok, slots, ""} -> slots
        {:continuation, parse} -> read(socket, parse)
      end
    end
  end

  # A node that does not know its own name leaves it empty.
  defp parse([_first | _rest] = slots, asked) do
    {:ok,
     for [first, last, [host, port | _id] | _replicas] <- slots do
       {first, last, {if(host in [nil, ""], do: asked, else: host), port}}
     end}
  end

  defp parse(_no_slots, _asked), do: nil
end
