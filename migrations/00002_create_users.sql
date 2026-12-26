-- +goose Up
-- id guarda o hex do ObjectID (24 caracteres) para manter o formato de token e rotas durante a migração.
CREATE TABLE users (
    id            text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{24}$'),
    name          text        NOT NULL,
    email         text        NOT NULL,
    password_hash text        NOT NULL,
    created_at    timestamptz NOT NULL,
    CONSTRAINT users_email_key UNIQUE (email)
);

-- +goose Down
DROP TABLE users;
