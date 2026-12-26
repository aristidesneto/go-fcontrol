---
name: "Migrations e seeds"
description: "Use ao criar ou alterar migrations goose ou seeds SQL."
applyTo: "migrations/**/*.sql,seeds/**/*.sql"
---

# Migrations e seeds (PostgreSQL + goose)

Siga a seção "Banco de dados (PostgreSQL)" do `AGENTS.md`.

- Migration: `-- +goose Up` e `-- +goose Down` obrigatórios; Down desfaz exatamente o Up.
- Nunca editar migration já commitada; criar uma nova com `make migrate-create name=<nome>`.
- `id uuid PRIMARY KEY` sem default (UUID gerado na aplicação).
- Tabela de dono: `user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE` e índice `<tabela>_user_id_idx`.
- Datas em `timestamptz`; dinheiro em `bigint` centavos; `invoice_month` em `char(7)`.
- Seed: IDs fixos `00000000-0000-0000-<grupo>-<seq>`, `INSERT ... ON CONFLICT (id) DO UPDATE SET` com todas as colunas editáveis, `Down` apagando só pelos IDs do próprio seed.
- Seed nunca tem senha em texto: usar hash bcrypt de `make hash`.
- Ordem de seeds: users → categories → credit_cards → transactions → installments.
