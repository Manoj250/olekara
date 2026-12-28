defmodule WsGateway.Bus.Murmur2 do
  @moduledoc "Kafka's own partitioner. Any other hash gives a chat two writers."

  import Bitwise

  @mix 0x5BD1E995
  @seed 0x9747B28C
  @uint32 0xFFFFFFFF
  @positive 0x7FFFFFFF

  @spec partition(binary(), pos_integer()) :: non_neg_integer()
  def partition(key, count), do: rem(hash(key) &&& @positive, count)

  @spec hash(binary()) :: non_neg_integer()
  def hash(key), do: key |> mix(bxor(@seed, byte_size(key))) |> finish()

  defp mix(<<word::little-32, rest::binary>>, hash) do
    product = word * @mix &&& @uint32
    scrambled = bxor(product, product >>> 24) * @mix &&& @uint32
    mix(rest, bxor(hash * @mix &&& @uint32, scrambled))
  end

  defp mix(<<>>, hash), do: hash

  defp mix(tail, hash),
    do: bxor(hash, :binary.decode_unsigned(tail, :little)) * @mix &&& @uint32

  defp finish(hash) do
    mixed = bxor(hash, hash >>> 13) * @mix &&& @uint32
    bxor(mixed, mixed >>> 15)
  end
end
