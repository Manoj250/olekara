defmodule WsGateway.IAM do
  @moduledoc "Asks iam, the only owner of sessions and membership."

  alias WsGateway.{Fault, Id}

  @type caller :: %{user_id: Id.t(), session_id: Id.t(), expires_at: DateTime.t()}
  @typedoc "The kind is missing when `can_read` is false."
  @type access :: %{
          required(:can_read) => boolean(),
          required(:can_send) => boolean(),
          optional(:kind) => String.t()
        }

  @callback verify(token :: String.t()) :: {:ok, caller()} | {:error, Fault.t()}
  @callback access([{chat_id :: Id.t(), user_id :: Id.t()}]) ::
              {:ok, [access()]} | {:error, Fault.t()}
  @callback live_sessions([Id.t()]) :: {:ok, [Id.t()]} | {:error, Fault.t()}

  def verify(token), do: adapter().verify(token)

  @doc "Answers in the order asked."
  def access(checks), do: adapter().access(checks)

  def live_sessions(session_ids), do: adapter().live_sessions(session_ids)

  defp adapter, do: Application.fetch_env!(:ws_gateway, :iam)
end
