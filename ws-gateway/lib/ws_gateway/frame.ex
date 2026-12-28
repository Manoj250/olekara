defmodule WsGateway.Frame do
  @moduledoc "Collects the broadcast messages a viewer gets in one push. What does not fit is dropped."

  alias Olekara.Chat.V1.ChatEvent
  alias WsGateway.Messages

  @enforce_keys [:events, :size]
  defstruct [:events, :size]

  @type t :: %__MODULE__{events: [binary()], size: non_neg_integer()}

  @doc "The first event always fits, and tells the caller when the frame ends."
  @spec add(t() | nil, event :: binary()) :: t()
  def add(nil, event) do
    Process.send_after(self(), :frame_ended, setting(:interval))
    %__MODULE__{events: [event], size: byte_size(event)}
  end

  def add(%__MODULE__{} = frame, event) do
    size = frame.size + byte_size(event)

    if size <= setting(:limit),
      do: %{frame | events: [event | frame.events], size: size},
      else: frame
  end

  @spec body(t()) :: map()
  def body(frame) do
    events = frame.events |> Enum.reverse() |> Enum.map(&ChatEvent.decode/1)
    %{messages: for(%{event: {:message, message}} <- events, do: Messages.body(message))}
  end

  defp setting(name), do: Application.fetch_env!(:ws_gateway, __MODULE__)[name]
end
