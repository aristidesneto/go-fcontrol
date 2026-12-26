-- +goose Up
-- Soma de amount_cents por transação = amount_cents do lançamento.
INSERT INTO installments (transaction_id, number, user_id, amount_cents, due_date, invoice_month, paid_date) VALUES
    ('00000000-0000-0000-0004-000000000004', 1, '00000000-0000-0000-0000-000000000001', 10000, '2026-12-10 00:00:00-03', '2026-12', NULL),
    ('00000000-0000-0000-0004-000000000004', 2, '00000000-0000-0000-0000-000000000001', 10000, '2027-01-10 00:00:00-03', '2027-01', NULL),
    ('00000000-0000-0000-0004-000000000004', 3, '00000000-0000-0000-0000-000000000001', 10000, '2027-02-10 00:00:00-03', '2027-02', NULL),
    ('00000000-0000-0000-0004-000000000007', 1, '00000000-0000-0000-0000-000000000002', 15000, '2027-01-27 00:00:00-03', '2027-01', NULL)
ON CONFLICT (transaction_id, number) DO UPDATE SET
    user_id = excluded.user_id,
    amount_cents = excluded.amount_cents,
    due_date = excluded.due_date,
    invoice_month = excluded.invoice_month,
    paid_date = excluded.paid_date;

-- +goose Down
DELETE FROM installments WHERE transaction_id IN (
    '00000000-0000-0000-0004-000000000004',
    '00000000-0000-0000-0004-000000000007'
);
