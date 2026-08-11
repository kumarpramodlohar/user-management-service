-- gen_random_uuid() is built into PostgreSQL core as of v13 — no extension
-- required (the docker-compose stack runs postgres:17-alpine).

CREATE TABLE users (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    email         TEXT        NOT NULL,
    password_hash TEXT        NOT NULL,
    first_name    TEXT        NOT NULL,
    last_name     TEXT        NOT NULL DEFAULT '',
    role          TEXT        NOT NULL DEFAULT 'user',
    is_active     BOOLEAN     NOT NULL DEFAULT true,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT users_role_check CHECK (role IN ('user', 'admin'))
);

-- Partial unique index, not a plain UNIQUE constraint: uniqueness is only
-- enforced among *active* rows. This lets a soft-deleted account's email be
-- reused by a new registration, matching UserRepository's contract that
-- GetByID/GetByEmail/List only ever see active users — a soft-deleted row
-- is otherwise invisible, so its email shouldn't stay permanently reserved.
CREATE UNIQUE INDEX users_email_active_idx ON users (LOWER(email)) WHERE is_active = true;
