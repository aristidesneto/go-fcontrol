# Plano de migração: MongoDB → PostgreSQL

Escopo: backend `go-fcontrol-api`. Ambiente de desenvolvimento local, sem produção.
Dados atuais são descartáveis: não há migração de dados; o banco é recriado a partir das migrations.
Não é necessário manter a API funcionando durante a migração: cada fase pode quebrar o fluxo anterior até o cutover final, desde que o estado final esteja validado.

## Decisões

| # | Tema | Decisão | Status |
|---|------|---------|--------|
| 1 | Formato de ID | `uuid` (v7 gerado no Go) | Confirmado pelo usuário; aplicado na fase 2 (`uuid.NewV7`) |
| 2 | Dinheiro | `bigint` em centavos em todos os campos monetários (`amount_cents`, `limit_cents`, parcelas) | Recomendado, confirmar |
| 3 | Stack de acesso | `pgx/v5` + `pgxpool`, `sqlc` para queries, `goose` para migrations | Recomendado, confirmar |
| 4 | Dados existentes | Descartar; banco recriado a partir das migrations (sem script de migração) | Definido |
| 5 | Convivência Mongo/PG | Não necessária; migração direta por fase | Definido |

Pré-requisito de contrato: `amount` e `installments` passam a ser inteiros em centavos. Hoje os testes de parcela usam `float64` (ex.: `33.33`) e o OpenAPI diz que as parcelas vêm em centavos. Esse ajuste é uma mudança de API e fica em fase própria (fase 5, antes de persistir).

## Dependências entre escopos

```mermaid
flowchart LR
  users --> auth[auth / refresh_tokens]
  users --> categories
  users --> credit_cards
  categories --> transactions
  credit_cards --> transactions
  transactions --> installments
```

A ordem segue essa dependência de chave estrangeira.

## Fases

Em todas as fases, os testes de repositório rodam contra PostgreSQL real (container), sem mock do driver.

### Fase 0: infraestrutura

- `compose.yaml`: serviço `postgres:17` com healthcheck. O serviço `mongo` é removido somente na fase 6.
- `src/configs/`: `DATABASE_URL` em `env.go` e `.env.example` (sem valores reais); pool `pgxpool` em `database.go`; ping com timeout.
- `migrations/`: arquivos goose.
- `Makefile`: alvos `migrate-up` e `migrate-down`.
- Helper de teste que sobe o banco e aplica as migrations.

Aceite: `gofmt -l .` vazio, `go vet ./...`, `go build ./...`; ping no PostgreSQL funcionando.

### Fase 1: users

- Arquivos: `models/user.go`, `repositories/user_repository.go`, `services/user_service.go` (+ teste), `controllers/user_controller.go`.
- Schema: `users(id uuid pk, name text not null, email text not null, password_hash text not null, created_at timestamptz not null)`, com índice único em `lower(email)`.
- Repositório com interface definida no service. `pgx.ErrNoRows` e violação de unicidade (`23505`) viram erros de domínio.
- Aceite: criar, buscar por e-mail, e-mail duplicado retorna 422, `password_hash` nunca aparece na resposta. Senha armazenada com hash (bcrypt ou argon2id), verificar no código atual antes de tocar.

### Fase 2: auth e refresh tokens

- Arquivos: `services/auth_service.go`, `services/token_service.go`, `repositories/refresh_token_repository.go`, `controllers/auth_controller.go`, `middlewares/auth_middleware.go`.
- Schema: `refresh_tokens(id uuid pk, user_id uuid fk, family_id uuid, token_hash text unique, expires_at timestamptz, revoked_at timestamptz null, created_at timestamptz)`, com índices em `family_id` e `expires_at`.
- Não há TTL nativo no PostgreSQL. O índice TTL do Mongo (`ttl_expires_at`) é substituído por `services.RunRefreshTokenCleanup`, que chama `DeleteExpired` (`DELETE FROM refresh_tokens WHERE expires_at < $1`) na inicialização e a cada hora. É iniciado em `main.go` em goroutine com contexto cancelado no shutdown.
- O `sub` do JWT passa de ObjectID para UUID. Tokens emitidos antes da migração deixam de valer (esperado).
- Aceite: login, refresh com rotação de família, logout, `/auth/me`; reutilização de refresh revogado revoga a família inteira.
- Estado: concluída. Migration `00003` aplicada no PostgreSQL local (`make migrate-up`, versão 3). `DeleteExpired` validado contra PostgreSQL real (token expirado removido, token válido preservado). Testes de `services` e `repositories` cobrem login, rotação, reutilização e logout.

### Fase 3: categories

- Arquivos: `models/category.go`, `repositories/category_repository.go`, `services/category_service.go`, `controllers/category_controller.go`.
- Schema: `categories(id uuid pk, user_id uuid fk, name text, color text, type text check in ('income','expense'))`, com índice em `user_id`. `unique(user_id, name)` não foi implementado: aguarda confirmação.
- Estado: código reescrito para PostgreSQL (`00004_create_categories.sql`, pgx). Não validado: sem build nem testes nesta etapa, por instrução. `transactions` (fase 5) ainda usa Mongo e pode não compilar com `CategoryID` como UUID até a fase 5.
- Aceite: CRUD escopado por `user_id`; leitura de categoria de outro usuário retorna 404.

### Fase 4: credit_cards

- Arquivos: `models/credit_card.go`, `repositories/credit_card_repository.go`, `services/credit_card_service.go` (+ teste), `controllers/credit_card_controller.go`.
- Schema: `credit_cards(id uuid pk, user_id uuid fk on delete cascade, name text, closing_day int check 1..31, due_day int check 1..31, limit_cents bigint null check >= 0, created_at timestamptz, updated_at timestamptz null)`, com índice em `user_id`. `created_at`/`updated_at` foram acrescentados ao plano original porque o model e a resposta da API já os expõem.
- Estado: concluída. Migration `00005` aplicada; o `ON DELETE RESTRICT` de `transactions.credit_card_id` foi criado na fase 5, e a exclusão de cartão com lançamento vinculado retorna 409 (validado).
- Exclusão com lançamento vinculado: `transactions.credit_card_id` com `ON DELETE RESTRICT`. O erro de FK é convertido no 409 que já existe, sem `COUNT` manual.
- Aceite: cartão de outro usuário → 404; exclusão com vínculo → 409; ausência de `user_id` no token → 401.

### Fase 5: transactions e installments

- Arquivos: `models/transaction.go`, `repositories/transactions_repository.go`, `services/transaction_service.go`, `controllers/transaction_controller.go`, testes de fatura e cronograma.
- Remover de `transaction_service.go` a montagem de `bson.M`; consultas ficam no repositório.
- Schema:
  - `transactions(id uuid pk, user_id uuid fk, category_id uuid fk, credit_card_id uuid fk null, type text check in ('income','expense','transfer'), payment_method text check, amount_cents bigint check > 0, description text, notes text null, transaction_date timestamptz, due_date timestamptz null, paid_date timestamptz null, installment_count int, is_recurring bool, recurrence_start timestamptz null, recurrence_end timestamptz null, created_at, updated_at)`.
  - `installments(id uuid pk, transaction_id uuid fk on delete cascade, user_id uuid fk, number int, amount_cents bigint, due_date timestamptz, invoice_month char(7), paid_date timestamptz null)`, com índice `(user_id, invoice_month)`.
- Atualização de parcelas dentro de `pgx.Tx`: remove e reinsere as parcelas do lançamento.
- A regra de fatura (`applyCreditCard`, `invoiceDueMonth`, `dueDateIn`) não muda; só a persistência.
- Aceite: testes de fatura e cronograma passam; `invoice_month` retroativo, parcelas, cascata na exclusão validados no banco; `EXPLAIN` mostra uso do índice `(user_id, invoice_month)` na consulta de fatura.
- Estado: código reescrito para PostgreSQL. `TransactionInput` (`models/transaction.go`) é o payload; `models.Transaction` é só saída/domínio. Service recebe `userID` separado do input e depende de interfaces pequenas (`transactionStore`, `categoryFinder`, `creditCardFinder`). Controller usa `transactionError` (422/400/404/500 genérico) e router injeta os repositórios.
- Mudança de contrato: `amount` (float) -> `amount_cents` (int64) no lançamento e nas parcelas. `invoice_month` é rejeitado sem `payment_method = credit_card`.
- Divergências do schema planejado: o model não tem `recurrence_start`.
- `ON DELETE RESTRICT` de `transactions.credit_card_id` passa a existir com esta fase; o 409 da exclusão de cartão depende dela.
- Checks após a última edição: `gofmt -l .`, `go vet ./...` e `go build ./...` sem saída; `go test ./src/services -run 'TestGetTransactionsPassesMonthToStore|TestMonthRange|Invoice|BuildSchedule'` passou.
- Validado no PostgreSQL com a API real: fatura retroativa (compra 02-12-2026 com `invoice_month` 2027-01 gera parcelas em 2027-01, 2027-02 e 2027-03); fatura automática; 422 para `invoice_month` sem cartão; `month=2027-01` retorna o lançamento de 2026-12 com as 3 parcelas; exclusão de lançamento remove as parcelas em cascata (no banco, transações 1 → 0 e parcelas 3 → 0); 409 na exclusão de cartão com lançamento vinculado.
- Correção durante a validação: `GetTransactions` não preenchia `q.Month`, então a listagem por mês não casava parcelas de cartão. Coberto por `TestGetTransactionsPassesMonthToStore`.
- Pendente: `EXPLAIN` do índice `(user_id, invoice_month)` ainda não executado.

### Fase 6: cutover e remoção do MongoDB

- `go mod tidy` removendo `go.mongodb.org/mongo-driver/v2`.
- Remover `src/configs/database.go` (conexão Mongo) e `src/configs/setup.go` (`ConnectDB`/`GetCollection`, aparentemente sem uso; confirmar com referências LSP antes).
- Remover o serviço `mongo` do `compose.yaml`, e variáveis `MONGODB_*` de `.env.example`.
- `openapi.yaml`: IDs passam a ser UUID (remover pattern de ObjectID); `amount` e parcelas em centavos.
- Aceite: smoke completo na API (usuário → categoria → cartão → lançamento → fatura → exclusão); `sync` do Bruno com o `openapi.yaml` atualizado.
- Estado: concluída, exceto o `sync` do Bruno, ainda não executado. Smoke completo validado: login, categoria, cartão, fatura retroativa, listagem por mês, exclusão com cascata, 409 de cartão vinculado e 401 sem token.
- Container `controle-financas-back-mongodb-1` (órfão do compose antigo) parado e removido. O volume `controle-financas-back_mongodb_data` foi mantido; remover com `docker volume rm` quando quiser.

### Fase 7: dados

Sem migração de dados. Banco recriado a partir das migrations; dados de teste do Mongo são descartados.

## Verificação por fase

- `gofmt -l .` vazio, `go vet ./...`, `go build ./...`.
- Testes do escopo e dos seus chamadores.
- Smoke com `curl` nos endpoints do escopo.
- Mudança de contrato: atualizar `openapi.yaml` no mesmo commit.

## Commits

- Sem branch por fase (decisão do usuário).
- Commits por mudança lógica: schema/migration, repositório, service, controller, remoção de código.
- Formato: Conventional Commits (regra que estava no `AGENTS.md`, removido nesta etapa).

## Riscos

- Troca de ID invalida tokens e quebra o contrato com o frontend. Frontend precisa adaptar a fase 1.
- `float64` → `bigint` muda o contrato de `amount`. Fase própria, antes da persistência.
- Sem TTL nativo, a limpeza de refresh tokens precisa existir, senão a tabela cresce.
- Sem convivência Mongo/PG, o sistema fica indisponível entre o início da fase 1 e o fim da fase 6 (aceitável em desenvolvimento local).
