-- Every unique key contains the column that Citus would distribute its table by.
CREATE TABLE users (
  user_id uuid PRIMARY KEY
);

CREATE TABLE usernames (
  username text PRIMARY KEY,
  user_id uuid NOT NULL,
  password_hash text NOT NULL
);

CREATE TABLE login_attempts (
  username text PRIMARY KEY,
  window_start timestamptz NOT NULL,
  attempts integer NOT NULL
);

CREATE INDEX login_attempts_by_window ON login_attempts (window_start);

CREATE TABLE sessions (
  user_id uuid NOT NULL,
  device_id uuid NOT NULL,
  session_id uuid NOT NULL,
  device_name text NOT NULL,
  token_hash bytea NOT NULL,
  created_at timestamptz NOT NULL,
  expires_at timestamptz NOT NULL,
  PRIMARY KEY (user_id, device_id)
);

CREATE INDEX sessions_by_id ON sessions (session_id);

CREATE INDEX sessions_by_expiry ON sessions (expires_at);

CREATE TABLE session_tokens (
  token_hash bytea PRIMARY KEY,
  user_id uuid NOT NULL,
  device_id uuid NOT NULL
);

CREATE TABLE chats (
  chat_id uuid PRIMARY KEY,
  kind text NOT NULL,
  title text NOT NULL,
  add_policy text NOT NULL,
  creator_id uuid NOT NULL,
  created_at timestamptz NOT NULL
);

CREATE TABLE chat_members (
  chat_id uuid NOT NULL,
  user_id uuid NOT NULL,
  role text NOT NULL,
  joined_at timestamptz NOT NULL,
  PRIMARY KEY (chat_id, user_id)
);

CREATE INDEX chat_members_by_user ON chat_members (user_id, chat_id);

CREATE TABLE chat_bans (
  chat_id uuid NOT NULL,
  user_id uuid NOT NULL,
  PRIMARY KEY (chat_id, user_id)
);

CREATE TABLE direct_chats (
  first_user uuid NOT NULL,
  second_user uuid NOT NULL,
  chat_id uuid NOT NULL,
  PRIMARY KEY (first_user, second_user)
);

CREATE TABLE blocks (
  user_id uuid NOT NULL,
  blocked_id uuid NOT NULL,
  PRIMARY KEY (user_id, blocked_id)
);
