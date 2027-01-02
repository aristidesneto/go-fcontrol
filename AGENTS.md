# AGENTS.md

Guia para agentes e colaboradores deste repositório. Este arquivo é a fonte de verdade dos padrões do backend. Antes de criar ou alterar qualquer feature, siga o padrão já existente aqui e nos arquivos de referência indicados.

## Escopo

- Este repositório é o **backend** (API REST em Go). Alterações solicitadas para o projeto são feitas somente aqui.
- Não altere outro repositório (ex.: `../controle-financas-front`). Se uma mudança exigir ajuste do cliente, descreva-a na resposta e não a implemente.
- Não gere README, changelog ou documentação extra sem pedido explícito. Este arquivo e a `openapi.yaml` são as exceções mantidas.

## Stack

- Go 1.27, módulo `go-fcontrol-api`.
- Gin para HTTP. Porta `8080`. CORS restrito a `http://localhost:5173`, com credenciais.
- PostgreSQL 17 (imagem `postgres:17` no `compose.yaml`) via `github.com/jackc/pgx/v5` (`pgxpool`).
- Migrations e seeds com `github.com/pressly/goose/v3`, executado via `go tool goose` (declarado em `go.mod` como `tool`).
- Hot reload com `air` (`.air.toml`) dentro do container.
- Autenticação com JWT (`src/services/token_service.go`) e refresh token rotativo com família de sessões.

## Ambiente

- `make up` sobe `api` e `postgres` via `compose.yaml`.
- `make migrate-up`, `make migrate-status`, `make migrate-down`: schema.
- `make seed`, `make seed-reset`: dados de desenvolvimento.
- `make hash`: gera hash bcrypt para colar em seed.
- `.env` é local e nunca é commitado. Mudanças de configuração vão para `.env.example` sem valores reais.
- Variáveis: `DATABASE_URL` (API e goose), `TEST_DATABASE_URL` (testes de repositório).

## Arquitetura

Fluxo obrigatório: `router -> controller -> service -> repository -> PostgreSQL`.

| Camada | Pasta | Responsabilidade | Proibido |
| --- | --- | --- | --- |
| router | `src/routers/router.go` | registrar rotas e grupos, montar dependências | lógica |
| controller | `src/controllers/` | ler params/query/body, binding, chamar service, mapear erro para HTTP | regra de negócio, acesso ao banco |
| service | `src/services/` | regras de negócio e validação de domínio | `*gin.Context`, SQL |
| repository | `src/repositories/` | única camada com SQL (`pgxpool`) | regra de negócio, HTTP |
| model | `src/models/` | structs de domínio, input e response | reutilizar model como payload de entrada |
| response | `src/response/` | formato de resposta | - |
| configs | `src/configs/` | env, logger, pool | regra de negócio |
| middlewares | `src/middlewares/` | autenticação (`RequireAuth`, `CurrentUserID`) | - |

Regras:
- **Injeção por construtor.** Repositório recebe `*pgxpool.Pool`; service recebe a interface do repositório; controller recebe o service. Ex.: `NewCreditCardRepository(db)`, `NewCreditCardService(repo)`, `NewCreditCardController(service)`. Sem globais mutáveis além de `configs.DB`/`configs.EnvConfig` já existentes.
- **Interfaces no consumidor.** O service declara a interface que precisa (ex.: `creditCardStore`), pequena e sem métodos sobrando.
- **Um recurso = um conjunto de arquivos**: `x_controller.go`, `x_service.go`, `x_repository.go`, `models/x.go`, testes `x_service_test.go` / `x_repository_test.go`. Use o nome já existente: o projeto tem `transaction_*` e `transactions_repository.go`; em código novo, preferir `<recurso>_repository.go` (singular), como em `credit_card_repository.go`.
- **Não criar camadas extras** (ex.: "use case", "dto mapper", genéricos) sem necessidade concreta.

Referências de implementação: `credit_card_*` (CRUD completo com ownership, erros de domínio e FK) e `transaction_*` (regra de negócio com parcelas e fatura).

## Erros

- **Repositório**: retorna sentinelas de `src/repositories` (`ErrNotFound`, `ErrInUse`). Converte `pgx.ErrNoRows` para `ErrNotFound`; no repositório de cartões, FK `23503` (`pgForeignKeyViolation`) vira `ErrInUse`. Envolve demais erros com `fmt.Errorf("contexto: %w", err)`.
- **Service**: retorna sentinelas próprias (ex.: `ErrCreditCardNotFound`, `ErrCreditCardInUse`) ou `*services.ValidationError` com `Fields`. Traduz erro do repositório com `errors.Is`.
- **Controller**: mapeia para HTTP com `errors.Is` / `errors.As`. Não compara string de erro. Loga erro interno uma vez, na borda (`slog.Error`), e responde mensagem genérica.
- Nunca ignorar erro com `_`, nunca `panic` em request, nunca vazar mensagem de driver (`err.Error()` na resposta é proibido em código novo; `credit_card_controller.go` tem casos antigos que não devem ser copiados).

## Respostas HTTP

Formato (`response` e controllers):
- Sucesso: `{"message": "ok", "data": ...}`. Mensagens de criação podem ser específicas (ex.: `Credit card created successfully`), como já existe.
- Erro: `{"error": "mensagem para o cliente"}`. Mensagens para cliente em português.
- Validação de negócio: `422` com `{"error": "Validation failed", "fields": [{"field": "...", "message": "..."}]}`.

Status:
- `200` leitura e atualização. `201` criação de recurso (padrão para novas rotas `POST` de criação).
- `204` remoção, sem corpo.
- `400` JSON inválido, UUID inválido em path/body, parâmetro inválido.
- `401` token ausente, inválido ou expirado.
- `404` recurso inexistente **ou de outro usuário** (não revelar existência).
- `409` conflito de integridade (ex.: cartão com lançamentos vinculados, `ErrCreditCardInUse`).
- `422` regra de negócio com erro por campo.
- `500` erro interno, mensagem genérica.

Controllers (padrão a seguir):
- `ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)` com `defer cancel()`.
- Identidade do `userID` vem de `middlewares.CurrentUserID(c)`. **Nunca** aceitar `user_id` do body ou da query.
- Body com `http.MaxBytesReader(c.Writer, c.Request.Body, maxXBodyBytes)` antes do `ShouldBindJSON`.
- `uuid.Parse(c.Param("id"))` → `400` se inválido, antes de chamar o service.
- Listagens com limite máximo fixo no service (ex.: `maxCreditCardList = 100`). Listagem sem limite é proibida.

## Autenticação e segurança

- Rotas de lançamento, categoria e cartão ficam em grupo com `middlewares.RequireAuth(tokens)`. Rotas públicas: `POST /api/user/register`, `POST /api/auth/login`, `POST /api/auth/refresh`, `POST /api/auth/logout`.
- **Toda** consulta, atualização e remoção filtra por dono: `WHERE id = $1 AND user_id = $2`. Nunca buscar só por `id`.
- Não confiar em `user_id`, `category_id`, `credit_card_id` ou valores do body sem verificar existência e propriedade. Ex.: lançamento com cartão valida que o cartão é do mesmo usuário; categoria precisa ser do mesmo usuário e do mesmo tipo.
- SQL sempre parametrizado (`$1`, `$2`). Nunca montar SQL com string do usuário. Busca textual usa `ILIKE` com valor parametrizado, escapando `%`, `_` e `\`.
- Senhas: bcrypt antes de persistir; nunca retornar hash. `UserResponse` não tem campo de senha.
- Dinheiro: `int64` em centavos (`amount_cents`, `limit_cents`). Nunca `float64`.
- CORS: origens explícitas. Não usar `*` com credenciais.
- Não logar senha, token, refresh token ou body de request.

### Importação de faturas de cartão

- `POST /api/credit-card/:id/import` recebe CSV por `multipart/form-data`; a prévia (`dry_run=true`, padrão) não grava. A confirmação (`dry_run=false`) reconcilia e grava o lote atomicamente.
- `purchase_reference` é o mês da fatura, não o identificador da compra. `purchase_id` identifica a compra dentro do usuário e cartão; use o mesmo valor nas faturas seguintes. Para compras já cadastradas sem vínculo, a prévia apresenta candidatas para confirmação explícita com `transaction_id`. `action=new` confirma uma compra distinta.
- Não presumir que compras parecidas sejam duplicatas nem sobrescrever categoria ou pagamento de uma compra conciliada. Parcelas anteriores criadas na importação ficam em aberto. O contrato de CSV, os limites e a resolução de conflitos estão em `openapi.yaml` e `README.md`.
- A tabela `credit_card_import_identities` é uma associação de importação sem `id` próprio, identificada por `(user_id, credit_card_id, purchase_id)` e vinculada ao lançamento pelo mesmo usuário e cartão. Essa exceção não substitui a regra de `id` UUID para tabelas de recursos.
- CSVs de faturas podem conter dados financeiros pessoais; não adicioná-los a commits nem usá-los como fixtures em testes automatizados.

## Banco de dados (PostgreSQL)

### Migrations (`migrations/`)

Arquivo: `NNNNN_nome_snake_case.sql`, numeração sequencial de 5 dígitos. Criar com (`name` sem extensão):

```bash
make migrate-create name=create_nome_do_recurso
```

Estrutura obrigatória (goose):

```sql
-- +goose Up
CREATE TABLE exemplo (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    ...
);

CREATE INDEX exemplo_user_id_idx ON exemplo (user_id);

-- +goose Down
DROP TABLE exemplo;
```

Regras:
- `-- +goose Up` obrigatório. `-- +goose Down` deve desfazer exatamente o Up, na ordem inversa das dependências.
- **Nunca editar migration já aplicada ou commitada.** Corrigir com nova migration. Alterar só se ainda não foi publicada e só com aviso explícito.
- `id uuid PRIMARY KEY` **sem default**: o UUID é gerado na aplicação (`uuid.New()`), como nas demais tabelas.
- `user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE` em toda tabela de dono.
- Tipos: `text` para strings; `timestamptz` para datas (UTC na aplicação); `bigint` para centavos com `CHECK (... >= 0)` quando aplicável; `integer` com `CHECK` de faixa para dias/contagens; `char(7)` para `invoice_month` (`YYYY-MM`).
- Enum de domínio por `text ... CHECK (col IN (...))`, como em `categories.type` e `transactions.payment_method`.
- Índices nomeados `<tabela>_<colunas>_idx`, criados explicitamente. Índices de consulta frequente (`user_id` + data/fk) são obrigatórios.
- Constraints nomeadas quando forem `UNIQUE` (ex.: `users_email_key`, `refresh_tokens_token_hash_key`).
- FK para recurso que não deve ser apagado com lançamentos vinculados: `ON DELETE RESTRICT` (ex.: `credit_cards`). Demais: `CASCADE` ou sem `ON DELETE`, conforme a regra de negócio.
- `CREATE INDEX CONCURRENTLY` exige `-- +goose NO TRANSACTION` no topo do arquivo. Evitar salvo necessidade real.
- Migrations são só DDL/DML de schema. Não colocar dados de desenvolvimento aqui: isso é seed.

### Seeds (`seeds/`)

Executadas por goose com `-no-versioning` (não entram na tabela de versões de migrations). Comandos: `make seed` (aplica) e `make seed-reset` (executa o Down).

Arquivo: `NNNNN_nome.sql`, numeração na ordem de dependência: `users` → `categories` → `credit_cards` → `transactions` → `installments`. Seeds de tabela nova entram no fim.

- Padrão (copiar de `seeds/0000N_*.sql`):

```sql
-- +goose Up
INSERT INTO categories (id, user_id, name, color, type) VALUES
    ('00000000-0000-0000-0001-000000000001', '00000000-0000-0000-0000-000000000001', 'Alimentação', '#ff8800', 'expense')
ON CONFLICT (id) DO UPDATE SET
    user_id = excluded.user_id,
    name = excluded.name,
    color = excluded.color,
    type = excluded.type;

-- +goose Down
DELETE FROM categories WHERE id IN (
    '00000000-0000-0000-0001-000000000001'
);
```

Regras:
- **IDs fixos e legíveis**, no padrão `00000000-0000-0000-<grupo>-<sequencia>`. Usuários `...-0000-000000000001/2`; categorias `...-0001-...`; cartões `...-0003-...`; lançamentos `...-0004-...`. Novo grupo: próximo número livre, sem reutilizar.
- **Idempotente**: `INSERT ... ON CONFLICT (<chave>) DO UPDATE SET` listando todas as colunas editáveis. Reaplicar `make seed` não pode duplicar nem falhar.
- `Down` apaga **somente** pelos IDs fixos do próprio seed. Nunca `DELETE FROM tabela` sem filtro.
- Senhas: hash bcrypt já pronto nos seeds de usuário (`$2a$12$...`), gerado com `make hash`. Nunca senha em texto no seed. O hash é só para desenvolvimento.
- Dados financeiros coerentes com as regras: soma das parcelas de um lançamento igual a `amount_cents`; `invoice_month` consistente com o cartão; `category` do mesmo usuário e tipo do lançamento.
- Seeds são só para desenvolvimento. Não usar IDs de seed em testes automatizados de forma que dependam da base.
- Exceção à chave: `seeds/00005_installments.sql` usa `ON CONFLICT (transaction_id, number)`, pois parcelas não têm `id` fixo no seed. Use a chave natural quando não houver `id`.

## Features novas (checklist)

Antes de codar, comparar com o recurso de referência (`credit_card` para CRUD com ownership; `transaction` para regra de negócio). Ordem:

1. **Migration** `NNNNN_create_<recurso>.sql` com Up/Down, FK para `users` com `ON DELETE CASCADE` e índice por `user_id`.
2. **Model** em `src/models/<recurso>.go`: struct de domínio com tags `bson`-free (`json` e `db` conforme os demais), separada de `XInput` (payload) e `XResponse`, se houver campo sensível ou gerado.
3. **Repository**: SQL parametrizado, `user_id` em todo filtro, `ErrNotFound`/`ErrInUse` tratados.
4. **Service**: interface pequena no consumidor, validação de domínio, sentinelas de erro, `ValidationError` por campo.
5. **Controller**: timeout, `CurrentUserID`, `uuid.Parse`, `MaxBytesReader`, mapeamento de erro com `errors.Is`/`errors.As`, status conforme a tabela acima.
6. **Router**: registrar no grupo autenticado correto. Sem lógica.
7. **OpenAPI**: atualizar `openapi.yaml` na mesma mudança (ver próxima seção).
8. **Seed** (se útil para desenvolvimento) com IDs fixos e Down.
9. **Testes** (ver seção de testes).

## OpenAPI (`openapi.yaml`)

- A `openapi.yaml` é o **contrato** consumido pelo frontend. O front lê este arquivo antes de implementar qualquer coisa. Por isso **toda mudança de rota, payload, response, status, query param ou campo** deve atualizar a spec na mesma mudança. Não deixar para depois.
- Descrever o comportamento **real** do código (status, mensagens de validação, campos gerados pelo servidor). Divergência conhecida deve estar anotada na descrição, não escondida.
- Reutilizar `components/schemas`, `components/responses` (`BadRequest`, `NotFound`, `ValidationError`, `InternalError`, `Unauthorized`) e `components/parameters` existentes. Não duplicar schema.
- Para campos derivados no servidor (ex.: `initials`, `invoice_month`, `installments`), marcar como "Gerado pelo servidor" na descrição.
- Dinheiro: `type: integer`, `format: int64`, com unidade em centavos no nome (`*_cents`).
- Validar antes de entregar: `python3 -c "import yaml; yaml.safe_load(open('openapi.yaml'))"` (ou ferramenta equivalente) deve passar.
- Rotas protegidas herdam `security: bearerAuth` do topo; rotas públicas declaram `security: []`.
- Não remover campos ou rotas existentes sem aviso de breaking change na resposta e na descrição.

## Testes

- **Service**: testes de tabela com fakes que implementam a interface do próprio service. Cobrir limites, erros de domínio e arredondamento. Exemplos: `credit_card_service_test.go`, `transaction_invoice_test.go`.
- **Repository**: teste contra PostgreSQL real. Usa `TEST_DATABASE_URL` e faz `t.Skip` quando ausente. Não mockar o driver (`pgx`). Exemplo: `user_repository_test.go`. Rodar com as migrations aplicadas (`make migrate-up`).
- **Models** (regras puras, ex.: `Initials`): tabela de casos em `*_test.go` no mesmo pacote.
- Testes determinísticos: tempo injetado ou data fixa (ex.: `time.Date(2026, 12, 26, ...)`), sem `time.Now()` nas asserções. Isolados: criar dados com UUID novo e limpar em `t.Cleanup`.
- Não testar implementação repetida, getters, echo de mock ou apenas "não dá erro".
- Teste de regressão para cada bug corrigido.

## Verificação (antes de entregar)

Executar, nesta ordem, após a última edição:

```bash
gofmt -l .          # deve sair vazio
go vet ./...
go build ./...
go test ./...       # com TEST_DATABASE_URL para os testes de repositório
```

Se mexeu em migrations ou seeds: `make migrate-down && make migrate-up && make seed-reset && make seed` contra o banco local, e registrar o resultado.

Se mexeu em `openapi.yaml`: validar o YAML.

Relatar na resposta os comandos executados e seus resultados. O que não foi verificado no ambiente deve ser dito explicitamente.

## Commits

- **Nunca commitar por iniciativa própria.** Alterações ficam no worktree até o usuário confirmar explicitamente o commit, caso a caso. Isso vale mesmo após concluir e verificar uma tarefa.

Seguir [Conventional Commits](https://www.conventionalcommits.org/pt-br/v1.0.0/).

Formato:

```
<tipo>(<escopo>): <descrição>

<corpo opcional>

<rodapé opcional>
```

- **Tipos**: `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `build`, `ci`, `chore`, `style`, `revert`.
- **Escopo**: recurso ou camada, em minúsculas: `transaction`, `category`, `credit-card`, `user`, `auth`, `migration`, `seeds`, `openapi`, `config`, `docker`, `deps`. Omitir só quando for transversal.
- **Descrição**: modo imperativo, em português, minúscula no início, sem ponto final, até 72 caracteres. Ex.: `feat(credit-card): adiciona endpoint de listagem de cartões`.
- **Corpo**: obrigatório quando o motivo não é óbvio pelo diff. Explicar o porquê, com linhas de até 72 caracteres.
- **Breaking change**: `!` após o escopo ou rodapé `BREAKING CHANGE: <o que quebrou e como migrar>`.
- **Uma mudança lógica por commit.** Não misturar refatoração com correção ou nova feature. Migration e seed de um recurso podem ir no mesmo commit da feature que os usa, mas não misturados com outra feature.
- Cada commit deve passar em `gofmt`, `go vet` e `go build`.
- Não usar mensagens genéricas (`wip`, `ajustes`, `fix`, `update`, `commit`).
- Antes de commitar: `git status`. Nunca commitar `.env`, `tmp/`, binários, `fcontrol` (binário de `make build`), segredos ou dados locais.
- Não reescrever histórico publicado (`push --force`) sem autorização explícita.

## Código

- `gofmt`, `go vet`. Nomes curtos e claros. Getters sem prefixo `Get` em código novo.
- Propagar `context.Context` do request até o `pgx`.
- Goroutines sempre com ciclo de vida definido (contexto ou canal de parada).
- Pré-alocar slices quando o tamanho é conhecido (`make([]T, 0, limit)`).
- Não usar `interface{}`/`any` quando um tipo concreto resolve.
- Não deixar código comentado, `TODO` sem issue, funções não usadas ou shims de renomeação.
- Antes de renomear símbolo exportado, localizar todas as referências (`lsp references`).
- Comentários e mensagens para o cliente em português, no mesmo estilo do arquivo editado.
- Após alterar `go.mod`, rodar `go mod tidy`.

## Entrega

- Responder em português.
- Listar os comandos de verificação executados e seus resultados.
- Dizer explicitamente o que não foi possível verificar.
