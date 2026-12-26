-- +goose Up
CREATE TABLE credit_cards (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name text NOT NULL,
    closing_day integer NOT NULL CHECK (closing_day BETWEEN 1 AND 31),
    due_day integer NOT NULL CHECK (due_day BETWEEN 1 AND 31),
    limit_cents bigint NULL CHECK (limit_cents >= 0),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NULL
);

CREATE INDEX credit_cards_user_id_idx ON credit_cards (user_id);

-- +goose Down
DROP TABLE credit_cards;
