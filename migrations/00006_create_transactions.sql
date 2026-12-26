-- +goose Up
CREATE TABLE transactions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    category_id uuid NOT NULL REFERENCES categories (id),
    credit_card_id uuid NULL REFERENCES credit_cards (id) ON DELETE RESTRICT,
    invoice_month char(7) NULL,
    type text NOT NULL CHECK (type IN ('income', 'expense', 'transfer')),
    payment_method text NOT NULL CHECK (payment_method IN ('cash', 'bank_transfer', 'credit_card', 'debit_card', 'pix')),
    amount_cents bigint NOT NULL CHECK (amount_cents > 0),
    description text NOT NULL,
    notes text NULL,
    transaction_date timestamptz NOT NULL,
    due_date timestamptz NOT NULL,
    paid_date timestamptz NULL,
    installment_count int NOT NULL DEFAULT 0 CHECK (installment_count BETWEEN 0 AND 360),
    is_recurring boolean NOT NULL DEFAULT false,
    recurrence_end timestamptz NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NULL,
    CHECK ((payment_method = 'credit_card') = (credit_card_id IS NOT NULL))
);

CREATE INDEX transactions_user_id_transaction_date_idx ON transactions (user_id, transaction_date);
CREATE INDEX transactions_credit_card_id_idx ON transactions (credit_card_id);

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
DROP TABLE transactions;
