-- +goose Up
ALTER TABLE transactions
    ADD CONSTRAINT transactions_id_user_card_key UNIQUE (id, user_id, credit_card_id);

CREATE TABLE credit_card_import_identities (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    credit_card_id uuid NOT NULL REFERENCES credit_cards (id) ON DELETE CASCADE,
    purchase_id text NOT NULL CHECK (char_length(purchase_id) BETWEEN 1 AND 128),
    transaction_id uuid NOT NULL,
    CONSTRAINT credit_card_import_identities_user_card_purchase_key UNIQUE (user_id, credit_card_id, purchase_id),
    CONSTRAINT credit_card_import_identities_user_card_transaction_key UNIQUE (user_id, credit_card_id, transaction_id),
    CONSTRAINT credit_card_import_identities_transaction_fkey FOREIGN KEY (transaction_id, user_id, credit_card_id)
        REFERENCES transactions (id, user_id, credit_card_id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE credit_card_import_identities;
ALTER TABLE transactions DROP CONSTRAINT transactions_id_user_card_key;
