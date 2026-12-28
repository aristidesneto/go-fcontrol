-- +goose Up
ALTER TABLE transactions ADD COLUMN recurrence_id uuid NULL;

CREATE INDEX transactions_user_id_recurrence_id_idx ON transactions (user_id, recurrence_id);

-- +goose Down
DROP INDEX transactions_user_id_recurrence_id_idx;

ALTER TABLE transactions DROP COLUMN recurrence_id;
