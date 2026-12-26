-- +goose Up
INSERT INTO users (id, name, email, password_hash, created_at)
VALUES
    ('00000000-0000-0000-0000-000000000001', 'Administrador', 'admin@admin.com', '$2a$12$7yIPzBI6moFxOc.r2HfTi.rvd6VbbwaangUCRnYFPI2tVqFNh5TfW', '2026-12-01 00:00:00-03'),
    ('00000000-0000-0000-0000-000000000002', 'Administrador 2', 'admin2@admin.com', '$2a$12$7yIPzBI6moFxOc.r2HfTi.rvd6VbbwaangUCRnYFPI2tVqFNh5TfW', '2026-12-01 00:00:00-03')
ON CONFLICT (id) DO UPDATE SET
    name = excluded.name,
    email = excluded.email,
    password_hash = excluded.password_hash;

-- +goose Down
DELETE FROM users WHERE id IN (
    '00000000-0000-0000-0000-000000000001',
    '00000000-0000-0000-0000-000000000002'
);
