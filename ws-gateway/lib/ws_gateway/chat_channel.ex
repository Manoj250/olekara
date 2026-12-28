defmodule WsGateway.ChatChannel do
  use Phoenix.Channel, restart: :temporary

  alias Olekara.Chat.V1.{ChatEvent, ControlEvent}
  alias WsGateway.{Fanout, Fault, Frame, IAM, Id, Limits, Live, Messages, Outbox, Receipts, Recheck}

  # Subscribing comes first, so a removal during the check is not missed.
  @impl Phoenix.Channel
  def join("chat:" <> chat_id, _params, socket) do
    user_id = socket.assigns.user_id

    with :ok <- if(Id.valid?(chat_id), do: :ok, else: {:error, Fault.request_invalid()}),
         :ok <- subscribe([Fanout.control(user_id), Fanout.chat(chat_id)]),
         {:ok, access} <- access(chat_id, user_id) do
      Live.put_chat(socket.transport_pid, chat_id, user_id)
      chat = %{chat_id: chat_id, can_send: access.can_send, kind: access.kind, frame: nil}
      {:ok, assign(socket, chat)}
    else
      {:error, fault} -> {:error, Fault.refuse(fault)}
    end
  end

  @impl Phoenix.Channel
  def handle_in("send", body, socket) do
    with :ok <- Limits.take(:sends, socket.assigns.user_id),
         {:ok, message} <- Messages.parse(body, socket.assigns),
         :ok <- if(socket.assigns.can_send, do: :ok, else: {:error, Fault.send_forbidden()}),
         :ok <- slow_mode(socket.assigns),
         :ok <- Messages.produce(message, socket.assigns.kind) do
      {:reply, :ok, socket}
    else
      {:error, fault} ->
        {:reply, {:error, Map.put(Fault.refuse(fault), :msg_id, body["msg_id"])}, socket}
    end
  end

  @impl Phoenix.Channel
  def handle_info({:fanout, "chat:" <> _id, payload}, %{assigns: %{kind: "broadcast"}} = socket),
    do: {:noreply, assign(socket, :frame, Frame.add(socket.assigns.frame, payload))}

  def handle_info({:fanout, "chat:" <> _chat_id, payload}, socket) do
    {name, body} = payload |> ChatEvent.decode() |> body()
    Outbox.push(socket, name, body, byte_size(payload))
    {:noreply, socket}
  end

  def handle_info({:fanout, _control, payload}, %{assigns: assigns} = socket) do
    case ControlEvent.decode(payload) do
      %{event: {:access_changed, %{chat_id: id}}} when id == assigns.chat_id ->
        assigns.chat_id |> access(assigns.user_id) |> apply_access(socket)

      _other ->
        {:noreply, socket}
    end
  end

  def handle_info(:frame_ended, %{assigns: %{frame: frame}} = socket) do
    Outbox.push(socket, "messages", Frame.body(frame), frame.size)
    {:noreply, assign(socket, :frame, nil)}
  end

  def handle_info({:access, access}, socket), do: apply_access({:ok, access}, socket)

  def handle_info({:gap, channel}, socket) do
    # Broadcasts may lose messages, and a gap would make every viewer fetch at once.
    if channel == Fanout.chat(socket.assigns.chat_id) and socket.assigns.kind != "broadcast",
      do: push(socket, "gap", %{})

    Recheck.soon()
    {:noreply, socket}
  end

  defp slow_mode(%{kind: "broadcast", user_id: user_id}),
    do: Limits.take(:broadcast_sends, user_id)

  defp slow_mode(_assigns), do: :ok

  defp apply_access({:ok, %{can_read: true, can_send: can_send}}, socket),
    do: {:noreply, assign(socket, :can_send, can_send)}

  # Without an answer the chat closes too; the client joins again and is checked then.
  defp apply_access(_lost_or_unknown, socket), do: {:stop, {:shutdown, :access}, socket}

  defp access(chat_id, user_id) do
    case IAM.access([{chat_id, user_id}]) do
      {:ok, [%{can_read: true} = access]} -> {:ok, access}
      {:ok, _no_access} -> {:error, Fault.chat_not_found()}
      {:error, fault} -> {:error, fault}
    end
  end

  defp subscribe(channels) do
    if Enum.all?(channels, &(Fanout.subscribe(&1) == :ok)),
      do: :ok,
      else: {:error, Fault.fanout_unavailable()}
  end

  defp body(%{event: {:message, message}}), do: {"message", Messages.body(message)}

  defp body(%{event: {:watermark, receipt}}),
    do: {"watermark", Receipts.body(receipt)}
end
