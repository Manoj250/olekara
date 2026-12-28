defmodule WsGateway.Id do
  @uuid_v7 ~r/\A[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\z/

  @type t :: String.t()

  @spec valid?(term()) :: boolean()
  def valid?(id), do: is_binary(id) and id =~ @uuid_v7
end
