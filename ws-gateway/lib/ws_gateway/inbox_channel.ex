defmodule WsGateway.InboxChannel do
  use Phoenix.Channel, restart: :temporary

  alias Olekara.Chat.V1.{ControlEvent, Notify}
  alias WsGateway.{Fanout, Fault, IAM, Limits, Live, Outbox, Receipts}

  @impl Phoenix.Channel
  def join("inbox", _params, socket) do
    user_id = socket.assigns.user_id

    with :ok <- Fanout.subscribe(Fanout.control(user_id)),
         :ok <- Fanout.subscribe(Fanout.notify(user_id)) do
      {:ok, assign(socket, :known, MapSet.new())}
    else
      {:error, _reason} -> {:error, Fault.refuse(Fault.fanout_unavailable())}
    end
  end

  @impl Phoenix.Channel
  def handle_in("receipt", body, socket) do
    with :ok <- Limits.take(:receipts, socket.assigns.user_id),
         {:ok, receipt} <- Receipts.parse(body, socket.assigns.user_id),
         {:ok, socket} <- member(socket, receipt.chat_id),
         :ok <- Receipts.produce(receipt) do
      {:reply, :ok, socket}
    else
      {:error, fault} -> {:reply, {:error, Fault.refuse(fault)}, socket}
    end
  end

  @impl Phoenix.Channel
  def handle_info({:fanout, channel, payload}, socket) do
    if channel == Fanout.notify(socket.assigns.user_id),
      do: payload |> Notify.decode() |> announce(byte_size(payload), socket),
      else: payload |> ControlEvent.decode() |> forget(socket)
  end

  def handle_info({:gap, channel}, socket) do
    if channel == Fanout.notify(socket.assigns.user_id), do: push(socket, "gap", %{})
    {:noreply, assign(socket, :known, MapSet.new())}
  end

  # An open chat already shows its messages.
  defp announce(notify, size, socket) do
    if not Live.open?(socket.transport_pid, notify.chat_id),
      do: Outbox.push(socket, "notify", %{chat_id: notify.chat_id, seq: notify.seq}, size)

    {:noreply, socket}
  end

  defp forget(%{event: {:access_changed, %{chat_id: chat_id}}}, socket),
    do: {:noreply, update(socket, &MapSet.delete(&1, chat_id))}

  defp forget(_event, socket), do: {:noreply, socket}

  defp member(%{assigns: %{known: known, user_id: user_id}} = socket, chat_id) do
    if chat_id in known do
      {:ok, socket}
    else
      case IAM.access([{chat_id, user_id}]) do
        {:ok, [%{can_read: true, kind: "broadcast"}]} -> {:error, Fault.request_invalid()}
        {:ok, [%{can_read: true}]} -> {:ok, update(socket, &remember(&1, chat_id))}
        {:ok, _no_access} -> {:error, Fault.chat_not_found()}
        {:error, fault} -> {:error, fault}
      end
    end
  end

  defp remember(known, chat_id) do
    if MapSet.size(known) < Application.fetch_env!(:ws_gateway, __MODULE__)[:known_chats],
      do: MapSet.put(known, chat_id),
      else: MapSet.new([chat_id])
  end

  defp update(socket, change), do: assign(socket, :known, change.(socket.assigns.known))
end
