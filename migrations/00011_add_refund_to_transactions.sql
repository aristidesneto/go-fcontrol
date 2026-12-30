-- +goose Up
ALTER TABLE transactions
    ADD COLUMN refund_of_id uuid NULL,
    DROP CONSTRAINT transactions_type_check,
    ADD CONSTRAINT transactions_type_check
        CHECK (type IN ('income', 'expense', 'transfer', 'refund')),
    ADD CONSTRAINT transactions_refund_check
        CHECK ((type = 'refund') = (refund_of_id IS NOT NULL)),
    ADD CONSTRAINT transactions_refund_of_fkey
        FOREIGN KEY (refund_of_id, user_id) REFERENCES transactions (id, user_id);

CREATE INDEX transactions_refund_of_id_idx ON transactions (refund_of_id);

-- +goose Down
DELETE FROM transactions WHERE type = 'refund';

DROP INDEX transactions_refund_of_id_idx;

ALTER TABLE transactions
    DROP CONSTRAINT transactions_refund_of_fkey,
    DROP CONSTRAINT transactions_refund_check,
    DROP CONSTRAINT transactions_type_check,
    ADD CONSTRAINT transactions_type_check CHECK (type IN ('income', 'expense', 'transfer')),
    DROP COLUMN refund_of_id;
