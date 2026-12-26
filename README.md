# Fcontrol — Backend

> WIP

API REST do **Controle de Finanças** (Fcontrol): usuários com autenticação JWT, categorias, cartões de crédito e lançamentos (receitas e despesas, à vista ou parcelados), persistidos em **PostgreSQL**.

Este repositório é somente o backend. O frontend (Vue 3 + TypeScript) é um projeto separado e tem seu próprio README.

O contrato completo da API está em [`openapi.yaml`](openapi.yaml), importável em Bruno, Postman e outros clientes.

## Stack

- [Go](https://go.dev/) 1.27 (módulo `go-fcontrol-api`)
- [Gin](https://gin-gonic.com/) 1.10 com `gin-contrib/cors`
- [PostgreSQL](https://www.postgresql.org/) 17 com [pgx](https://github.com/jackc/pgx) v5 (`pgxpool`)
- [goose](https://github.com/pressly/goose) v3 para migrations SQL (declarado com `tool` no `go.mod`)
- [golang-jwt](https://github.com/golang-jwt/jwt) v5 para o access token (HS256)
- `golang.org/x/crypto` (bcrypt) para hash de senha
- [godotenv](https://github.com/joho/godotenv) para carregar o `.env`
- [air](https://github.com/air-verse/air) para recarregar o servidor em desenvolvimento
- Docker e Docker Compose

## Estrutura

```
.
├── main.go                  # Bootstrap: .env, logger, PostgreSQL, CORS, limpeza de refresh tokens, shutdown gracioso
├── migrations/              # Migrations SQL (goose)
├── src/
│   ├── configs/             # Variáveis de ambiente, logger (slog), pool PostgreSQL
│   ├── routers/router.go    # Registro de rotas e grupos (sem lógica)
│   ├── middlewares/         # Autenticação por Bearer token
│   ├── controllers/         # Binding de entrada, chamada do service, erro para HTTP
│   ├── services/            # Regras de negócio: parcelas, faturas, autenticação, validação
│   ├── repositories/        # Único ponto com SQL
│   ├── models/              # Structs de domínio
│   └── response/            # Formato padrão de resposta
├── openapi.yaml             # Contrato da API (OpenAPI 3.0.3)
├── compose.yaml             # Serviços api (com hot reload) e postgres
├── Dockerfile               # Imagem de desenvolvimento (golang + air)
├── .air.toml                # Configuração do hot reload
├── Makefile                 # Atalhos de build, Docker Compose e migrations
└── .env.example             # Variáveis de ambiente
```

Fluxo de uma requisição: `router` → `controller` (bind e forma do payload) → `service` (regras) → `repository` (SQL) → PostgreSQL.

## Pré-requisitos

- Docker e Docker Compose (caminho recomendado), ou
- Go 1.27+ e uma instância do PostgreSQL 17 acessível, se for rodar fora do Docker

## Configuração

Copie o exemplo e ajuste:

```bash
cp .env.example .env
```

| Variável | Descrição | Exemplo |
| --- | --- | --- |
| `APP_NAME` | Nome da aplicação (obrigatória na inicialização) | `fcontrol` |
| `DATABASE_URL` | String de conexão PostgreSQL | `postgres://fcontrol:fcontrol@localhost:5432/fcontrol?sslmode=disable` |
| `JWT_SECRET` | Segredo HS256 do access token; no mínimo 32 bytes | `troque-por-um-segredo-com-32-bytes-ou-mais` |
| `LOG_LEVEL` | Nível de log: `debug`, `info`, `warn`, `error` (padrão `info`) | `debug` |

> `LoadConfig` falha na inicialização se o `.env` não existir, se `APP_NAME` ou `DATABASE_URL` estiverem vazias, ou se `JWT_SECRET` tiver menos de 32 bytes.
>
> Variáveis já definidas no ambiente têm precedência sobre o `.env`. O `compose.yaml` define `DATABASE_URL` apontando para o host `postgres`, que é o nome do serviço dentro do Compose.

## Como executar

### Com Docker (recomendado)

```bash
make up              # docker compose up -d: sobe api e postgres
make logs            # acompanha os logs
make down            # derruba os containers
make migrate-up      # aplica as migrations no PostgreSQL local (localhost:5432)
```

A API fica disponível em `http://localhost:8080`. O PostgreSQL roda na porta `5432` com usuário `fcontrol` e senha `fcontrol` (definidos em `compose.yaml`, apenas para desenvolvimento).

O container `api` monta o diretório atual em `/app` e roda `air`, então alterações em arquivos `.go` recompilam o servidor automaticamente. As migrations **não** rodam sozinhas no container: execute `make migrate-up` após subir o banco pela primeira vez ou após criar uma migration nova. O `make migrate-up` roda no host (`go tool goose`), então exige Go instalado mesmo no fluxo com Docker.

### Localmente

```bash
go mod download
make migrate-up
make build           # gera ./fcontrol
./fcontrol
```

O `make` não lê o `.env`. Se o PostgreSQL não estiver em `localhost:5432`, passe a URL direto (`make migrate-up DATABASE_URL=postgres://...`) ou exporte a variável.

### Migrations

| Comando | Ação |
| --- | --- |
| `make migrate-up` | Aplica as migrations pendentes |
| `make migrate-down` | Reverte a última migration |
| `make migrate-status` | Mostra o estado de cada migration |
| `make migrate-create name=<nome>` | Cria um novo arquivo SQL em `migrations/` |

## Autenticação

- `POST /auth/login` valida e-mail e senha. Retorna `access_token` (JWT, válido por 15 minutos) no corpo e grava o refresh token (30 dias) em cookie `HttpOnly` restrito a `/auth`.
- `POST /auth/refresh` rotaciona o refresh token. Reuso de um token já rotacionado revoga toda a família de sessões.
- `POST /auth/logout` revoga a sessão atual.
- `GET /auth/me` retorna o usuário autenticado.
- Rotas de categoria, cartão e lançamento exigem `Authorization: Bearer <access_token>`. A identidade vem do token: `user_id` não é aceito no body nem na query.
- Cadastro de usuário (`POST /user`) é público.
- Refresh tokens expirados são removidos por uma rotina em background, na inicialização e a cada hora (`main.go`).

## Endpoints

Todas as respostas são JSON. Sucesso: `{ "message": "...", "data": ... }`. Erros de entrada retornam `400`; falhas de validação de negócio retornam `422` com a lista `fields`; recurso de outro usuário retorna `404`. Detalhes de cada rota estão no `openapi.yaml`.

| Método | Caminho | Auth | Descrição |
| --- | --- | --- | --- |
| `GET` | `/` | não | Mensagem de boas-vindas |
| `POST` | `/user` | não | Cadastra usuário (`name`, `email`, `password`) |
| `POST` | `/auth/login` | não | Login; retorna `access_token` |
| `POST` | `/auth/refresh` | cookie | Rotaciona o refresh token |
| `POST` | `/auth/logout` | cookie | Revoga a sessão |
| `GET` | `/auth/me` | sim | Usuário autenticado |
| `GET` | `/category/all` | sim | Lista categorias (filtros `name`, `type`) |
| `POST` | `/category` | sim | Cria categoria |
| `PUT` | `/category/:id` | sim | Atualiza categoria |
| `DELETE` | `/category/:id` | sim | Remove categoria |
| `GET` | `/credit-card` | sim | Lista cartões do usuário |
| `GET` | `/credit-card/:id` | sim | Busca cartão |
| `POST` | `/credit-card` | sim | Cria cartão |
| `PUT` | `/credit-card/:id` | sim | Atualiza cartão |
| `DELETE` | `/credit-card/:id` | sim | Remove cartão |
| `GET` | `/transaction` | sim | Lista lançamentos (filtros de mês, tipo, categoria e nome) |
| `GET` | `/transaction/:id` | sim | Busca lançamento com suas parcelas |
| `POST` | `/transaction` | sim | Cria lançamento, à vista ou parcelado |
| `PUT` | `/transaction/:id` | sim | Atualiza lançamento e recalcula parcelas |
| `DELETE` | `/transaction/:id` | sim | Remove lançamento |
| `GET` | `/dashboard/summary` | sim | Resumo do mês para o dashboard (`month`, `due_days`) |

### Modelo de lançamento

- Valores monetários são inteiros em centavos: `amount_cents` (ex.: `10000` = R$ 100,00). Não há ponto flutuante no contrato.
- IDs são UUID.
- `type`: `income` (receita) ou `expense` (despesa). `transfer` existe no enum, mas a criação aceita apenas `income` e `expense`.
- `payment_method`: `cash`, `bank_transfer`, `credit_card`, `debit_card` ou `pix`.
- `installment_count`: `0` ou omitido para à vista. Com parcelas, `due_date` é obrigatório e o serviço gera as parcelas (`installments`).
- Lançamento parcelado sempre retorna o array `installments` completo.
- Com `payment_method: credit_card`, `credit_card_id` é obrigatório e deve ser um cartão do usuário. Com qualquer outra forma de pagamento, `credit_card_id` é rejeitado.
- `invoice_month` (`YYYY-MM`) é opcional com cartão e permite lançar em faturas retroativas. Sem ele, a fatura é calculada pela data da compra e pelo dia de fechamento do cartão. O vencimento cai no mesmo mês do fechamento quando `due_day` é maior que `closing_day`; caso contrário, no mês seguinte.

### Listagem de lançamentos

`GET /transaction` aceita os parâmetros de query abaixo. Sem parâmetros, retorna despesas do mês atual (fuso `America/Sao_Paulo`).

| Parâmetro | Valores | Padrão |
| --- | --- | --- |
| `month` | `YYYY-MM` | mês atual |
| `type` | `expense`, `income`, `all` | `expense` |
| `category_id` | UUID de categoria do usuário | sem filtro |
| `name` | busca parcial, sem diferenciar maiúsculas, na descrição | sem filtro |

### Resumo do dashboard

`GET /dashboard/summary` devolve tudo que a tela inicial precisa em uma chamada: `totals` (receita, despesa e saldo do mês), `due_soon` (despesas não pagas com vencimento na janela, com até 5 `items` em ordem de vencimento), `monthly` (12 meses até o mês de referência), `expenses_by_category` (com a cor da própria categoria) e `recent_transactions` (até 5 lançamentos).

| Parâmetro | Valores | Padrão |
| --- | --- | --- |
| `month` | `YYYY-MM` | mês atual (`America/Sao_Paulo`) |
| `due_days` | inteiro entre `0` e `365` | `7` |

- Competência igual à de `GET /transaction`: cartão entra pela fatura (`invoice_month`) e cada parcela entra no mês dela. Lançamento sem parcelas usa uma parcela implícita, com o `due_date` e o `paid_date` do próprio lançamento.
- "Hoje" é a data do servidor, não a do navegador.
- Índices usados pelas consultas: `transactions (user_id, transaction_date)`, `installments (user_id, invoice_month)` e a chave primária de `installments`.

## Exemplos

```bash
# 1. Cadastrar usuário
curl -X POST http://localhost:8080/user \
  -H "Content-Type: application/json" \
  -d '{"name":"Ana","email":"ana@example.com","password":"senha-forte-123"}'

# 2. Login: pega o access_token e grava o refresh token em cookies.txt
curl -c cookies.txt -X POST http://localhost:8080/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"ana@example.com","password":"senha-forte-123"}'

# 3. Criar categoria (substitua TOKEN pelo access_token)
curl -X POST http://localhost:8080/category \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"Alimentação","color":"#ff8800","type":"expense"}'

# 4. Listar despesas do mês atual
curl -H "Authorization: Bearer $TOKEN" http://localhost:8080/transaction

# 5. Despesa parcelada em 3x, no cartão, com categoria da etapa 3
curl -X POST http://localhost:8080/transaction \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"category_id":"<uuid-da-categoria>","type":"expense","amount_cents":10000,"description":"Notebook","payment_method":"credit_card","credit_card_id":"<uuid-do-cartao>","transaction_date":"2026-12-24T12:00:00Z","due_date":"2026-12-31T12:00:00Z","installment_count":3}'
```

## Configuração de CORS

Em `main.go`, a origem permitida é fixa em `http://localhost:5173` (porta padrão do Vite), com credenciais habilitadas. Para outra origem, altere `config.AllowOrigins`.

## Desenvolvimento

```bash
make build         # compila o binário ./fcontrol
gofmt -l .         # deve retornar vazio
go vet ./...       # análise estática
go test ./...      # testes unitários; testes de repositório são pulados sem TEST_DATABASE_URL
```

- Testes de repositório (`src/repositories/user_repository_test.go`) exigem `TEST_DATABASE_URL` apontando para um PostgreSQL com as migrations aplicadas.
- `make sync-bruno-openapi` sincroniza o `openapi.yaml` com a coleção do Bruno. O caminho de destino está definido no `Makefile`.

## Limitações conhecidas

- **Sem paginação:** listagens têm limite máximo fixo no código (`maxTransactionsPerList`, `maxCategoryList`). Não há paginação por página ou cursor.
- **Transferências:** `TransferTransaction` existe no modelo, mas a criação só aceita `income` e `expense`.
- **Parcelas no dashboard:** `GET /dashboard/summary` soma cada parcela no próprio mês, mas `recent_transactions` e a listagem de `GET /transaction` mostram o valor total do lançamento. Um parcelado aparece com o valor cheio na lista e com o valor da parcela nos totais.
- **Credenciais do `compose.yaml`:** usuário e senha do PostgreSQL são fixos e servem apenas para desenvolvimento.
