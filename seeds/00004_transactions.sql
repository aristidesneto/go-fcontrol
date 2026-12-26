-- +goose Up
INSERT INTO transactions (id, user_id, category_id, credit_card_id, invoice_month, type, payment_method, amount_cents, description, notes, transaction_date, due_date, paid_date, installment_count, is_recurring, recurrence_end, created_at, updated_at) VALUES
    -- Administrador
    ('00000000-0000-0000-0004-000000000001', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0001-000000000002', NULL, NULL, 'income', 'bank_transfer', 850000, 'Salário dezembro', NULL, '2026-12-05 09:00:00-03', '2026-12-05 00:00:00-03', '2026-12-05 09:00:00-03', 0, false, NULL, '2026-12-01 00:00:00-03', NULL),
    ('00000000-0000-0000-0004-000000000002', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0001-000000000001', NULL, NULL, 'expense', 'pix', 45990, 'Supermercado', NULL, '2026-12-10 18:30:00-03', '2026-12-10 00:00:00-03', '2026-12-10 18:30:00-03', 0, false, NULL, '2026-12-01 00:00:00-03', NULL),
    ('00000000-0000-0000-0004-000000000003', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0001-000000000003', NULL, NULL, 'expense', 'bank_transfer', 180000, 'Aluguel', 'Vence todo dia 10', '2026-12-05 09:00:00-03', '2026-12-10 00:00:00-03', NULL, 0, true, NULL, '2026-12-01 00:00:00-03', NULL),
    ('00000000-0000-0000-0004-000000000004', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0001-000000000004', '00000000-0000-0000-0003-000000000001', '2026-12', 'expense', 'credit_card', 30000, 'Notebook parcelado', NULL, '2026-12-03 14:00:00-03', '2026-12-10 00:00:00-03', NULL, 3, false, NULL, '2026-12-01 00:00:00-03', NULL),
    -- Administrador 2
    ('00000000-0000-0000-0004-000000000005', '00000000-0000-0000-0000-000000000002', '00000000-0000-0000-0002-000000000002', NULL, NULL, 'income', 'bank_transfer', 200000, 'Projeto freelance', NULL, '2026-12-15 10:00:00-03', '2026-12-15 00:00:00-03', '2026-12-15 10:00:00-03', 0, false, NULL, '2026-12-01 00:00:00-03', NULL),
    ('00000000-0000-0000-0004-000000000006', '00000000-0000-0000-0000-000000000002', '00000000-0000-0000-0002-000000000001', NULL, NULL, 'expense', 'debit_card', 8990, 'Cinema e jantar', NULL, '2026-12-18 21:00:00-03', '2026-12-18 00:00:00-03', '2026-12-18 21:00:00-03', 0, false, NULL, '2026-12-01 00:00:00-03', NULL),
    ('00000000-0000-0000-0004-000000000007', '00000000-0000-0000-0000-000000000002', '00000000-0000-0000-0002-000000000003', '00000000-0000-0000-0003-000000000002', '2027-01', 'expense', 'credit_card', 15000, 'Consulta médica', NULL, '2026-12-22 11:00:00-03', '2027-01-27 00:00:00-03', NULL, 1, false, NULL, '2026-12-01 00:00:00-03', NULL)
ON CONFLICT (id) DO UPDATE SET
    user_id = excluded.user_id,
    category_id = excluded.category_id,
    credit_card_id = excluded.credit_card_id,
    invoice_month = excluded.invoice_month,
    type = excluded.type,
    payment_method = excluded.payment_method,
    amount_cents = excluded.amount_cents,
    description = excluded.description,
    notes = excluded.notes,
    transaction_date = excluded.transaction_date,
    due_date = excluded.due_date,
    paid_date = excluded.paid_date,
    installment_count = excluded.installment_count,
    is_recurring = excluded.is_recurring,
    recurrence_end = excluded.recurrence_end;

-- +goose Down
DELETE FROM transactions WHERE id IN (
    '00000000-0000-0000-0004-000000000001',
    '00000000-0000-0000-0004-000000000002',
    '00000000-0000-0000-0004-000000000003',
    '00000000-0000-0000-0004-000000000004',
    '00000000-0000-0000-0004-000000000005',
    '00000000-0000-0000-0004-000000000006',
    '00000000-0000-0000-0004-000000000007'
);
