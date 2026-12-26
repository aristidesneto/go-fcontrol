-- +goose Up
CREATE TABLE installments (
    transaction_id uuid NOT NULL REFERENCES transactions (id) ON DELETE CASCADE,
    number int NOT NULL CHECK (number >= 1),
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    amount_cents bigint NOT NULL CHECK (amount_cents >= 0),
    due_date timestamptz NOT NULL,
    invoice_month char(7) NULL,
    paid_date timestamptz NULL,
    PRIMARY KEY (transaction_id, number)
);

CREATE INDEX installments_user_id_invoice_month_idx ON installments (user_id, invoice_month);

-- +goose Down
DROP TABLE installments;
