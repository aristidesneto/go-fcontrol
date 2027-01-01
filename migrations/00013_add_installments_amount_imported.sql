-- +goose Up
ALTER TABLE installments
    ADD COLUMN amount_imported boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE installments DROP COLUMN amount_imported;
