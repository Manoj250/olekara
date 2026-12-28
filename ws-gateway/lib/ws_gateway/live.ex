defmodule WsGateway.Live do
  @moduledoc "The sessions and open chats on this pod. Entries end with their process."

  alias WsGateway.Id

  def child_spec(_options), do: Registry.child_spec(keys: :unique, name: __MODULE__)

  @spec put_session(Id.t()) :: :ok
  def put_session(session_id), do: put({:session, self()}, session_id)

  @spec put_chat(pid(), Id.t(), Id.t()) :: :ok
  def put_chat(socket_pid, chat_id, user_id),
    do: put({:chat, socket_pid, chat_id}, {chat_id, user_id})

  # Registry keeps an entry for a moment after its process has died.
  @spec open?(pid(), Id.t()) :: boolean()
  def open?(socket_pid, chat_id) do
    __MODULE__
    |> Registry.lookup({:chat, socket_pid, chat_id})
    |> Enum.any?(fn {pid, _check} -> Process.alive?(pid) end)
  end

  @spec sessions() :: [{pid(), Id.t()}]
  def sessions, do: select({:session, :_})

  @spec chats() :: [{pid(), {Id.t(), Id.t()}}]
  def chats, do: select({:chat, :_, :_})

  @spec counts() :: %{sockets: non_neg_integer(), chats: non_neg_integer()}
  def counts, do: %{sockets: count({:session, :_}), chats: count({:chat, :_, :_})}

  defp count(key), do: Registry.count_select(__MODULE__, [{{key, :_, :_}, [], [true]}])

  defp put(key, value) do
    {:ok, _owner} = Registry.register(__MODULE__, key, value)
    :ok
  end

  defp select(key),
    do: Registry.select(__MODULE__, [{{key, :"$1", :"$2"}, [], [{{:"$1", :"$2"}}]}])
end
