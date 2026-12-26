-- +goose Up
INSERT INTO credit_cards (id, user_id, name, closing_day, due_day, limit_cents, created_at, updated_at) VALUES
    ('00000000-0000-0000-0003-000000000001', '00000000-0000-0000-0000-000000000001', 'Nubank', 3, 10, 500000, '2026-12-01 00:00:00-03', NULL),
    ('00000000-0000-0000-0003-000000000002', '00000000-0000-0000-0000-000000000002', 'Inter', 20, 27, 300000, '2026-12-01 00:00:00-03', NULL)
ON CONFLICT (id) DO UPDATE SET
    user_id = excluded.user_id,
    name = excluded.name,
    closing_day = excluded.closing_day,
    due_day = excluded.due_day,
    limit_cents = excluded.limit_cents;

-- +goose Down
DELETE FROM credit_cards WHERE id IN (
    '00000000-0000-0000-0003-000000000001',
    '00000000-0000-0000-0003-000000000002'
);
