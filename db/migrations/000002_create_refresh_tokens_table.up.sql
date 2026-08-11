-- Redis (repository/redis/token_store.go, added in F4) is the source of
-- truth for refresh tokens at request time — token validity is checked
-- there, not here. This table is a durable audit/backup record: Redis TTLs
-- expire and reap entries automatically, so without a parallel Postgres
-- record there would be no way to answer "what sessions has this user ever
-- had" after the fact (support requests, security incident review).
--
-- No repository is implemented against this table in F3 — F4's
-- TokenRepository implementation writes here in addition to Redis.

CREATE TABLE refresh_tokens (
    id         UUID        PRIMARY KEY,
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked    BOOLEAN     NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX refresh_tokens_user_id_idx ON refresh_tokens (user_id);
