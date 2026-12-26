-- +goose Up
CREATE TABLE categories (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name text NOT NULL,
    color text NOT NULL,
    type text NOT NULL CHECK (type IN ('income', 'expense'))
);

CREATE INDEX categories_user_id_idx ON categories (user_id);

-- +goose Down
DROP TABLE categories;
