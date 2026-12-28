-- name: InsertUser :exec
INSERT INTO users (user_id) VALUES (@user_id);

-- name: InsertUsername :execrows
INSERT INTO usernames (username, user_id, password_hash)
VALUES (@username, @user_id, @password_hash)
ON CONFLICT DO NOTHING;

-- name: UserByName :one
SELECT * FROM usernames WHERE username = @username;

-- name: CountUsers :one
SELECT count(*) FROM users WHERE user_id = any(@user_ids::uuid[]);

-- name: CountLogin :one
INSERT INTO login_attempts AS stored (username, window_start, attempts)
VALUES (@username, @window_start, 1)
ON CONFLICT (username) DO UPDATE
  SET
    attempts = CASE stored.window_start
      WHEN excluded.window_start THEN stored.attempts + 1 ELSE 1
    END,
    window_start = excluded.window_start
RETURNING attempts;

-- name: OldLogins :many
SELECT username FROM login_attempts
WHERE window_start < @before
ORDER BY window_start LIMIT @batch::bigint;

-- name: DeleteOldLogins :exec
DELETE FROM login_attempts
WHERE username = any(@usernames::text[]) AND window_start < @before;

-- name: LockUser :exec
SELECT user_id FROM users WHERE user_id = @user_id FOR UPDATE;

-- name: DeleteDeviceSession :one
DELETE FROM sessions WHERE user_id = @user_id AND device_id = @device_id RETURNING *;

-- name: InsertSession :exec
INSERT INTO
  sessions
  (user_id, device_id, session_id, device_name, token_hash, created_at, expires_at)
VALUES
  (@user_id, @device_id, @session_id, @device_name, @token_hash, @created_at, @expires_at);

-- name: InsertToken :exec
INSERT INTO session_tokens (token_hash, user_id, device_id)
VALUES (@token_hash, @user_id, @device_id);

-- name: DeleteTokens :exec
DELETE FROM session_tokens WHERE token_hash = any(@token_hashes::bytea[]);

-- name: TokenOwner :one
SELECT user_id, device_id FROM session_tokens WHERE token_hash = @token_hash;

-- name: DeviceSession :one
SELECT * FROM sessions
WHERE user_id = @user_id AND device_id = @device_id AND token_hash = @token_hash;

-- name: Sessions :many
SELECT * FROM sessions
WHERE user_id = @user_id AND expires_at > @now
ORDER BY session_id;

-- name: LiveSessions :many
SELECT session_id FROM sessions
WHERE session_id = any(@session_ids::uuid[]) AND expires_at > @now;

-- name: DeleteSession :one
DELETE FROM sessions WHERE user_id = @user_id AND session_id = @session_id
RETURNING token_hash;

-- name: DeleteSessions :many
DELETE FROM sessions WHERE user_id = @user_id RETURNING session_id, token_hash;

-- name: ExpiredSessions :many
SELECT session_id FROM sessions
WHERE expires_at <= @now
ORDER BY expires_at LIMIT @batch::bigint;

-- name: DeleteSessionsByID :many
DELETE FROM sessions WHERE session_id = any(@session_ids::uuid[]) RETURNING token_hash;

-- name: InsertDirectChat :execrows
INSERT INTO direct_chats (first_user, second_user, chat_id)
VALUES (@first_user, @second_user, @chat_id)
ON CONFLICT DO NOTHING;

-- name: DirectChat :one
SELECT chats.* FROM direct_chats JOIN chats USING (chat_id)
WHERE first_user = @first_user AND second_user = @second_user;

-- name: InsertChat :exec
INSERT INTO chats (chat_id, kind, title, add_policy, creator_id, created_at)
VALUES (@chat_id, @kind, @title, @add_policy, @creator_id, @created_at);

-- name: LockChat :one
SELECT * FROM chats WHERE chat_id = @chat_id FOR UPDATE;

-- name: UpdateChat :exec
UPDATE chats SET title = @title, add_policy = @add_policy WHERE chat_id = @chat_id;

-- name: ChatOfMember :one
SELECT chats.* FROM chat_members JOIN chats USING (chat_id)
WHERE chat_members.chat_id = @chat_id AND user_id = @user_id;

-- name: BroadcastChat :one
SELECT * FROM chats WHERE chat_id = @chat_id AND kind = 'broadcast';

-- name: UserChats :many
SELECT chats.* FROM chat_members JOIN chats USING (chat_id)
WHERE user_id = @user_id AND chat_members.chat_id > @after
ORDER BY chat_members.chat_id LIMIT @page_size;

-- name: InsertMembers :many
INSERT INTO chat_members (chat_id, user_id, role, joined_at)
SELECT
  @chat_id, unnest(@user_ids::uuid[]), unnest(@roles::text[]),
  unnest(@joined_at::timestamptz[])
ON CONFLICT DO NOTHING
RETURNING user_id;

-- name: Member :one
SELECT * FROM chat_members WHERE chat_id = @chat_id AND user_id = @user_id;

-- name: Members :many
SELECT * FROM chat_members WHERE chat_id = @chat_id AND user_id > @after
ORDER BY user_id LIMIT @page_size;

-- name: OldestMember :one
SELECT * FROM chat_members WHERE chat_id = @chat_id ORDER BY joined_at, user_id LIMIT 1;

-- name: HasAdmin :one
SELECT exists(SELECT 1 FROM chat_members WHERE chat_id = @chat_id AND role = 'admin');

-- name: SetRole :execrows
UPDATE chat_members SET role = @role WHERE chat_id = @chat_id AND user_id = @user_id;

-- name: DeleteMember :execrows
DELETE FROM chat_members WHERE chat_id = @chat_id AND user_id = @user_id;

-- name: Access :many
WITH checks AS (
  SELECT unnest(@chat_ids::uuid[]) AS chat_id, unnest(@user_ids::uuid[]) AS user_id
)

SELECT DISTINCT
  chats.chat_id, checks.user_id::uuid AS user_id, chats.kind,
  (EXISTS (
    SELECT 1 FROM chat_bans AS ban
    WHERE ban.chat_id = chats.chat_id AND ban.user_id = checks.user_id
  ) OR chats.kind = 'direct' AND EXISTS (
    SELECT 1 FROM chat_members AS other JOIN blocks
      ON
        (blocks.user_id = checks.user_id AND blocks.blocked_id = other.user_id)
        OR (blocks.user_id = other.user_id AND blocks.blocked_id = checks.user_id)
    WHERE other.chat_id = chats.chat_id
  ))::boolean AS blocked
FROM checks
JOIN chats ON checks.chat_id = chats.chat_id
WHERE chats.kind = 'broadcast' OR EXISTS (
  SELECT 1 FROM chat_members AS member
  WHERE member.chat_id = chats.chat_id AND member.user_id = checks.user_id
);

-- name: InsertBan :exec
INSERT INTO chat_bans (chat_id, user_id) VALUES (@chat_id, @user_id)
ON CONFLICT DO NOTHING;

-- name: DeleteBan :exec
DELETE FROM chat_bans WHERE chat_id = @chat_id AND user_id = @user_id;

-- name: InsertBlock :exec
INSERT INTO blocks (user_id, blocked_id) VALUES (@user_id, @blocked_id)
ON CONFLICT DO NOTHING;

-- name: DeleteBlock :exec
DELETE FROM blocks WHERE user_id = @user_id AND blocked_id = @blocked_id;

-- name: Blocks :many
SELECT blocked_id FROM blocks WHERE user_id = @user_id AND blocked_id > @after
ORDER BY blocked_id LIMIT @page_size;
