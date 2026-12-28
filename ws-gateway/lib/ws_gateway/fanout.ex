defmodule WsGateway.Fanout do
  @moduledoc "Delivers {:fanout, channel, payload}, or {:gap, channel} when some may be lost."

  @callback subscribe(channel :: String.t()) :: :ok | {:error, term()}

  @doc "Returns once events are flowing. Ends when the calling process does."
  @spec subscribe(String.t()) :: :ok | {:error, term()}
  def subscribe(channel), do: Application.fetch_env!(:ws_gateway, :fanout).subscribe(channel)

  def chat(chat_id), do: "chat:" <> chat_id
  def notify(user_id), do: "user:" <> user_id <> ":notify"
  def control(user_id), do: "user:" <> user_id <> ":control"
end
