defmodule WsGateway.IAM.Memory do
  @moduledoc "Follows `contracts/api/iam-internal.yaml`."

  @behaviour WsGateway.IAM

  use Agent

  alias WsGateway.Fault

  @none %{can_read: false, can_send: false}

  def start_link(_options),
    do: Agent.start_link(fn -> %{sessions: %{}, access: %{}} end, name: __MODULE__)

  @impl WsGateway.IAM
  def verify(token) do
    case Agent.get(__MODULE__, & &1.sessions[token]) do
      nil -> {:error, Fault.token_invalid()}
      caller -> {:ok, caller}
    end
  end

  @impl WsGateway.IAM
  def access(checks) do
    answers = Agent.get(__MODULE__, fn state -> Enum.map(checks, &(state.access[&1] || @none)) end)
    if :unavailable in answers, do: {:error, Fault.iam_unavailable()}, else: {:ok, answers}
  end

  @impl WsGateway.IAM
  def live_sessions(session_ids) do
    live = Agent.get(__MODULE__, &for({_token, caller} <- &1.sessions, do: caller.session_id))
    {:ok, Enum.filter(session_ids, &(&1 in live))}
  end

  def put_session(token, caller), do: put(:sessions, token, caller)
  def delete_session(token), do: put(:sessions, token, nil)

  @doc "Sets the answer for one user in one chat; `:unavailable` makes the call fail."
  def put_access(chat_id, user_id, answer), do: put(:access, {chat_id, user_id}, answer)

  defp put(table, key, nil),
    do: Agent.update(__MODULE__, &%{&1 | table => Map.delete(&1[table], key)})

  defp put(table, key, value), do: Agent.update(__MODULE__, &put_in(&1, [table, key], value))
end
