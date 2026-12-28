# Client rules

We ship no client. Endpoints and frames are specified in `contracts/api/`. Any client that breaks one of
these rules loses, repeats or misorders messages, and the server cannot detect it.

**State kept on the device, per chat:** an outbox, the messages, and `contiguous_seq`, the
highest `seq` with no gap below it.

## Sending

1. Generate `msg_id` as a UUIDv7 and store the message in the outbox **before** the first send.
2. Retry with the same `msg_id` and the same payload. A new ID is a new message.
3. Retry with exponential backoff and jitter. Keep one message in flight per chat, or retries
   can reorder them.
4. Every send gets a reply. On `ok`, Kafka has it, so remove it from the outbox. On `error`,
   retry if `retryable` is true, otherwise show it as failed. No reply within the timeout means
   unknown: retry.
5. Show your own message by `msg_id` until it returns with a `seq`, then sort by `seq`.

## Receiving

6. Order by `seq`, never by time. Drop any `seq` you already hold.
7. Advance `contiguous_seq` only over an unbroken run. Holding 105 and 107 means it is 105.
8. A live `seq` above `contiguous_seq + 1` is a gap. Fetch it.

## Opening a chat, and reconnecting

9. Subscribe, wait for the confirmation, then fetch with `after_seq = contiguous_seq`. Buffer
   live messages until the fetch returns, then merge by `seq`.
10. With no local history, send no cursor. You get the newest page; scroll back with
    `before_seq`.
11. Never use `last_read_seq` as the fetch cursor. It says what the user saw on any device,
    not what this device holds.
12. Reconnect with exponential backoff and jitter. The server also drops a client that reads too
    slowly, without a word, so any unexplained close means: reconnect, then fetch as in rule 9.

## The `gap` event

13. On a `chat:{id}` topic, live messages of that chat may have been missed. It cannot say which.
    Fetch after a random delay, or when the user next looks at the chat.
14. On the `inbox` topic, notifications may have been missed. Refresh the chat list.

## Receipts

15. Send `delivered` when the message is stored on the device, and `read` when it is shown.
    Send only the highest `seq`, not one receipt per message. Send `read` for your own
    messages too, or they count as unread. On `REQUEST_LIMITED`, wait and send the newest `seq`.
16. Draw ticks by comparing `seq` with the other person's `last_delivered_seq` and
    `last_read_seq`. The first page of history includes them; updates then arrive live.

## Sessions

17. Generate `device_id` once per install and keep it. Store the token in the system keychain.
18. If the server closes the socket for a revoked session, sign in again. Do not reconnect.

## Broadcast chats

19. Live messages come in `messages` frames, and some are left out under load. Rules 7, 8 and 13
    do not apply: a missing `seq` is normal, so do not fetch it.
20. On opening, subscribe, then fetch the newest page with no cursor. Fetch older messages only
    when the user scrolls back.
21. Send no receipts. There are no ticks, unread counts or `notify` events.
22. `REQUEST_LIMITED` on a send usually means slow mode. Wait, then retry with the same `msg_id`.
