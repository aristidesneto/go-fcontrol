# Fcontrol — Backend

> WIP

API REST do **Controle de Finanças** (Fcontrol): cadastro de usuários, categorias e lançamentos financeiros (receitas, despesas e transferências), persistidos em MongoDB.

Este é o backend. O frontend (Vue 3 + TypeScript) fica em um diretório irmão, `../controle-financas-front`, e tem seu próprio README com a lista de telas e o status de integração.

## Stack

- [Go](https://go.dev/) (módulo `go-fcontrol-api`, `go 1.27` no `go.mod`)
- [Gin](https://gin-gonic.com/) 1.10 para HTTP, com `gin-contrib/cors`
- [MongoDB Go Driver](https://github.com/mongodb/mongo-go-driver) v2 para persistência
- [godotenv](https://github.com/joho/godotenv) para carregar o `.env`
- [air](https://github.com/air-verse/air) para recarregar o servidor em desenvolvimento
- Docker e Docker Compose para subir API e MongoDB

## Estrutura

```
.
├── main.go                  # Bootstrap: config, logger, MongoDB, CORS, servidor HTTP e shutdown gracioso
├── src/
│   ├── configs/             # Leitura do .env, logger (slog/JSON), conexão com MongoDB
│   ├── routers/router.go    # Definição das rotas
│   ├── controllers/         # Binding de entrada, validação e resposta HTTP
│   ├── services/            # Regras de negócio (ex.: cálculo de parcelas)
│   ├── repositories/        # Acesso às coleções MongoDB
│   ├── models/              # Structs de Category, Transaction, User e UserResponse
│   └── response/            # Estrutura de resposta genérica
├── compose.yaml             # Serviços api (com hot reload) e mongodb
├── Dockerfile               # Imagem de desenvolvimento (golang + air)
├── .air.toml                # Configuração do hot reload
├── Makefile                 # Atalhos de build e docker compose
└── .env.example             # Variáveis de ambiente
```

Fluxo de uma requisição: `router` → `controller` (bind/validação) → `service` → `repository` → MongoDB.

## Pré-requisitos

- Docker e Docker Compose (caminho recomendado), ou
- Go 1.27+ e uma instância do MongoDB acessível, se for rodar fora do Docker

## Configuração

Copie o exemplo e ajuste se necessário:

```bash
cp .env.example .env
```

| Variável | Descrição | Exemplo |
| --- | --- | --- |
| `MONGODB_URI` | String de conexão do MongoDB | `mongodb://user:pass@mongodb:27017/?retryWrites=true&w=majority` |
| `MONGODB_DATABASE` | Nome do banco | `fcontrol` |
| `APP_NAME` | Nome da aplicação (obrigatória na inicialização) | `fcontrol` |
| `LOG_LEVEL` | Nível de log: `debug`, `info`, `warn`, `error` (padrão `info`) | `debug` |

> `LoadConfig` falha na inicialização se `.env` não existir, ou se `APP_NAME`, `MONGODB_DATABASE` ou `MONGODB_URI` estiverem vazias.
>
> O `.env.example` não define `APP_NAME`. Adicione essa variável ao seu `.env`, senão a API não sobe.

## Como executar

### Com Docker (recomendado)

```bash
make up       # docker compose up -d: sobe api e mongodb
make logs     # acompanha os logs
make down     # derruba os containers
```

A API fica disponível em `http://localhost:8080`. O MongoDB roda na porta `27017` com usuário `user` e senha `pass` (definidos em `compose.yaml`).

O container `api` monta o diretório atual em `/app` e roda `air`, então alterações em arquivos `.go` recompilam o servidor automaticamente.

### Localmente

```bash
go mod download
go build -o fcontrol .    # ou: make build
./fcontrol
```

Nesse caso, ajuste `MONGODB_URI` para apontar para um host acessível (ex.: `localhost`), já que `mongodb` é o nome do serviço dentro do Compose.

## Endpoints

Todas as rotas respondem em JSON. Não há autenticação no backend atualmente (ver [Limitações](#limitações-conhecidas)).

| Método | Caminho | Descrição | Status de sucesso |
| --- | --- | --- | --- |
| `GET` | `/` | Mensagem de boas-vindas | `200` |
| `GET` | `/transaction` | Lista lançamentos; filtros via query string (campos de `Transaction`) | `200` |
| `POST` | `/transaction` | Cria lançamento (JSON) | `201` |
| `GET` | `/user` | Lista usuários; filtros via query string (`id`, `name`, `email`) | `200` |
| `POST` | `/user` | Cria usuário (JSON: `name`, `email`, `password`) | `200` |
| `GET` | `/category/all` | Lista categorias; filtros via query string (`user_id`, `name`, `color`, `type`) | `200` |
| `POST` | `/category` | Cria categoria (JSON) | `200` |
| `PUT` | `/category/:id` | Atualiza categoria | `200` |
| `DELETE` | `/category/:id` | Remove categoria | `204` |

Formato de sucesso: `{ "message": "ok", "data": ... }`. Erros de binding retornam `400` com `error` e `message`; falhas de validação de lançamento retornam `422` com a lista `fields`.

### Modelos principais

**Category**

```json
{
  "id": "65f0...",
  "user_id": "65ef...",
  "name": "Alimentação",
  "color": "#ff8800",
  "type": "expense"
}
```

`type`: `income` ou `expense`.

**Transaction**

Campos principais: `type` (`income`, `expense`), `amount` (> 0), `description`, `payment_method`, `transaction_date`, `due_date`, `paid`, `category_id`, `user_id`, `is_recurring`, `recurrence_end`, `installment_count` e `installments`.

Tipos e formas de pagamento (`src/models/transaction.go`):

- Tipo: `income`, `expense`, `transfer` (o binding aceita apenas `income` e `expense` na criação)
- Pagamento: `cash`, `bank_transfer`, `credit_card`, `debit_card`, `pix`

Regras de criação de lançamento (`src/services/transaction_service.go`):

- `user_id` é obrigatório.
- `amount` deve ser maior que zero.
- `payment_method` é obrigatório.
- Pagamento em `cash` não aceita parcelamento.
- Com `installment_count > 1`, `due_date` é obrigatório; as parcelas são calculadas pelo serviço.

**User**

`name`, `email`, `password` na criação; a resposta devolve apenas `id`, `name` e `email` (`UserResponse`).

### Exemplos

```bash
# Criar categoria
curl -X POST http://localhost:8080/category \
  -H "Content-Type: application/json" \
  -d '{"user_id":"65ef0000000000000000abcd","name":"Alimentação","color":"#ff8800","type":"expense"}'

# Listar categorias de um usuário
curl "http://localhost:8080/category/all?user_id=65ef0000000000000000abcd"

# Criar lançamento
curl -X POST http://localhost:8080/transaction \
  -H "Content-Type: application/json" \
  -d '{"user_id":"65ef0000000000000000abcd","category_id":"65f00000000000000000beef","type":"expense","amount":120.50,"description":"Mercado","payment_method":"pix","transaction_date":"2026-12-01T00:00:00Z"}'
```

## Configuração de CORS

Em `main.go`, a origem permitida é fixa em `http://localhost:5173` (porta padrão do Vite), com credenciais habilitadas. Para outra origem, altere `config.AllowOrigins`.

## Desenvolvimento

```bash
make build    # compila o binário ./fcontrol
go vet ./...  # análise estática
```

Não há testes automatizados no projeto no momento.

## Limitações conhecidas

- **Senhas em texto puro:** `UserService.CreateUser` grava `password` sem hash. Antes de qualquer uso real, usar bcrypt ou argon2.
- **Sem autenticação:** não há endpoint de login nem middleware de token. Os endpoints aceitam `user_id` livremente, e o frontend já envia `Authorization: Bearer <token>`, que o backend ignora.
- **Filtros de consulta:** os parâmetros de query são convertidos diretamente em filtro MongoDB. Não há paginação nem limite de resultados.
- **Credenciais no `compose.yaml`:** usuário e senha do MongoDB são fixos e servem apenas para desenvolvimento.
- **Transferências:** `TransferTransaction` existe no modelo, mas a criação só aceita `income` e `expense`.
- **Sem testes automatizados.**

## Integração com o frontend

O frontend espera a API em `VITE_API_URL` (padrão `http://localhost:8080`) e consome, hoje, apenas os endpoints de categoria. Detalhes em `../controle-financas-front/README.md`.
