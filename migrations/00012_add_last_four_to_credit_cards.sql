-- +goose Up
ALTER TABLE credit_cards
    ADD COLUMN last_four char(4) NULL CHECK (last_four ~ '^[0-9]{4}$');

-- +goose Down
ALTER TABLE credit_cards DROP COLUMN last_four;
