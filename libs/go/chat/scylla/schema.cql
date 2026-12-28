CREATE TABLE messages (
  chat_id uuid,
  bucket bigint,
  seq bigint,
  msg_id uuid,
  sender_id uuid,
  payload blob,
  created_at timestamp,
  PRIMARY KEY ((chat_id, bucket), seq)
) WITH CLUSTERING ORDER BY (seq DESC);

CREATE TABLE message_ids (
  chat_id uuid,
  msg_id uuid,
  seq bigint,
  PRIMARY KEY ((chat_id, msg_id))
);

CREATE TABLE chat_heads (
  chat_id uuid,
  last_seq bigint,
  PRIMARY KEY ((chat_id))
);

CREATE TABLE watermarks (
  chat_id uuid,
  user_id uuid,
  last_delivered_seq bigint,
  last_read_seq bigint,
  PRIMARY KEY ((chat_id), user_id)
);
