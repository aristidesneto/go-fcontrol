# Instruções do Projeto

A fonte de verdade dos padrões é o `AGENTS.md` na raiz. Leia-o antes de criar ou alterar código. Em caso de conflito, vale o `AGENTS.md`.

## Idioma e comunicação
- Responda em português do Brasil, de forma objetiva.
- Mantenha nomes de código, comandos, commits e identificadores em inglês.

## Stack e ferramentas
- Backend Go com Gin, PostgreSQL (`pgx/v5`) e goose para migrations.
- Go conforme `go.mod`. Não adicione dependências sem confirmação.

## Comandos úteis
- Subir ambiente: `make up`
- Migrations: `make migrate-up`, `make migrate-down`, `make migrate-create name=<nome>`
- Seeds: `make seed`, `make seed-reset`
- Verificação: `gofmt -l .`, `go vet ./...`, `go build ./...`, `go test ./...`

## Estrutura e convenções
- Fluxo `router -> controller -> service -> repository`. Só o repositório escreve SQL.
- Toda consulta de recurso do usuário filtra por `user_id` vindo de `middlewares.CurrentUserID(c)`. Nunca aceite `user_id` do body.
- Erros: sentinelas de domínio com `errors.Is` / `errors.As`. Nunca compare string de erro nem exponha mensagem do driver.
- Dinheiro em `int64` centavos. Nunca `float64`.
- Mudança de rota ou contrato atualiza `openapi.yaml` na mesma alteração; o frontend consome esse arquivo.

## Limites
- Não edite migrations já commitadas. Crie uma nova.
- Não leia nem altere `.env` ou segredos.
- Peça confirmação antes de adicionar dependências ou alterar contratos públicos.
- Rode `gofmt`, `go vet`, `go build` e os testes afetados após editar código.
