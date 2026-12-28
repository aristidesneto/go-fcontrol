-- +goose Up
-- Vencimento é uma data civil no fuso financeiro; pagamento continua sendo instante.
ALTER TABLE installments
    ALTER COLUMN due_date TYPE date
    USING (due_date AT TIME ZONE 'America/Sao_Paulo')::date;

-- Um lançamento sem parcelas recebe a parcela única com os dados antigos.
INSERT INTO installments (transaction_id, number, user_id, amount_cents, due_date, invoice_month, paid_date)
SELECT t.id, 1, t.user_id, t.amount_cents,
       (t.due_date AT TIME ZONE 'America/Sao_Paulo')::date,
       t.invoice_month, t.paid_date
FROM transactions t
WHERE NOT EXISTS (SELECT 1 FROM installments i WHERE i.transaction_id = t.id);

-- A parcela 1 é o registro canônico também para pagamentos únicos.
UPDATE transactions SET installment_count = 1 WHERE installment_count = 0;
ALTER TABLE transactions
    ALTER COLUMN installment_count SET DEFAULT 1,
    DROP CONSTRAINT transactions_installment_count_check,
    ADD CONSTRAINT transactions_installment_count_check CHECK (installment_count BETWEEN 1 AND 360);

-- O dono do lançamento é a fonte de verdade para corrigir parcelas legadas antes da FK.
UPDATE installments i
SET user_id = t.user_id
FROM transactions t
WHERE t.id = i.transaction_id AND i.user_id <> t.user_id;

-- Substitui a FK simples pela FK que também vincula o dono da parcela ao do lançamento.
ALTER TABLE transactions
    ADD CONSTRAINT transactions_id_user_id_key UNIQUE (id, user_id);
ALTER TABLE installments
    DROP CONSTRAINT installments_transaction_id_fkey,
    ADD CONSTRAINT installments_transaction_user_fkey
        FOREIGN KEY (transaction_id, user_id)
        REFERENCES transactions (id, user_id) ON DELETE CASCADE;

CREATE INDEX installments_user_id_due_date_idx ON installments (user_id, due_date);

-- Vencimento, fatura e pagamento passam a existir somente na parcela.
ALTER TABLE transactions
    DROP COLUMN invoice_month,
    DROP COLUMN due_date,
    DROP COLUMN paid_date;

-- +goose Down
ALTER TABLE transactions
    ADD COLUMN invoice_month char(7) NULL,
    ADD COLUMN due_date timestamptz NULL,
    ADD COLUMN paid_date timestamptz NULL;

UPDATE transactions t
SET invoice_month = i.invoice_month,
    due_date = (i.due_date::timestamp + TIME '12:00:00') AT TIME ZONE 'UTC',
    paid_date = i.paid_date
FROM installments i
WHERE i.transaction_id = t.id AND i.number = 1;

ALTER TABLE transactions ALTER COLUMN due_date SET NOT NULL;

DROP INDEX installments_user_id_due_date_idx;
ALTER TABLE installments
    DROP CONSTRAINT installments_transaction_user_fkey,
    ADD CONSTRAINT installments_transaction_id_fkey
        FOREIGN KEY (transaction_id) REFERENCES transactions (id) ON DELETE CASCADE;
ALTER TABLE transactions DROP CONSTRAINT transactions_id_user_id_key;

ALTER TABLE installments
    ALTER COLUMN due_date TYPE timestamptz
    USING ((due_date::timestamp + TIME '12:00:00') AT TIME ZONE 'UTC');

-- Volta ao contrato anterior: pagamento único representado por installment_count = 0
-- e estado de pagamento restaurado em transactions.paid_date.
ALTER TABLE transactions
    ALTER COLUMN installment_count SET DEFAULT 0,
    DROP CONSTRAINT transactions_installment_count_check,
    ADD CONSTRAINT transactions_installment_count_check CHECK (installment_count BETWEEN 0 AND 360);
UPDATE transactions SET installment_count = 0 WHERE installment_count = 1;
DELETE FROM installments i
USING transactions t
WHERE i.transaction_id = t.id AND t.installment_count = 0;
