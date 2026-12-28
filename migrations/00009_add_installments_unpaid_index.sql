-- +goose Up
CREATE INDEX installments_transaction_id_unpaid_idx ON installments (transaction_id) WHERE paid_date IS NULL;

-- +goose Down
DROP INDEX installments_transaction_id_unpaid_idx;
