# AGENTS.md

Instruções para agentes e colaboradores neste repositório.

## Escopo

- Este repositório é o **backend** (API REST em Go). Todas as alterações solicitadas para o projeto devem ser feitas somente aqui.
- Não altere nenhum outro repositório ou diretório do workspace, nem para ajustar contratos de API. Se uma mudança exigir ajuste do cliente, descreva-a na resposta e não a implemente.
- Não gere arquivos de documentação, changelog ou README de outros projetos.

## Stack

- Go (módulo `go-fcontrol-api`), Gin para HTTP, MongoDB Go Driver v2 (`go.mongodb.org/mongo-driver/v2`).
- Execução local via `make up` / `compose.yaml` (API com `air` em hot reload, MongoDB 8 em Docker).
- Porta da API: `8080`. CORS restrito a `http://localhost:5173`.

## Arquitetura

Fluxo obrigatório: `router -> controller -> service -> repository -> MongoDB`.

- **routers**: apenas registro de rotas e grupos. Sem lógica.
- **controllers**: leitura de params/query/body, binding, chamada do service, mapeamento de erro para HTTP. Sem regra de negócio e sem acesso direto ao banco.
- **services**: regras de negócio e validação de domínio. Não conhecem Gin nem `*gin.Context`; recebem `context.Context`. Erros de domínio são sentinelas ou tipos próprios, nunca strings comparadas.
- **repositories**: única camada que toca `*mongo.Collection`. Retornam tipos de domínio e erros tratados (ex.: `mongo.ErrNoDocuments` convertido para erro de domínio).
- **models**: structs de domínio com tags `bson` e `json`. Não reutilizar o model como payload de entrada sem filtrar campos sensíveis ou gerados pelo servidor.
- **response**: formato padrão de resposta (`status`, `message`, `data`). Respeitar o formato já usado.
- **configs**: carregamento de env, logger e conexão. Não colocar regra de negócio aqui.

Padrões:
- Injeção de dependência por construtor (`NewXService(repo)`, `NewXController(service)`). Sem globais mutáveis e sem singletons implícitos.
- Interfaces definidas no pacote consumidor (ex.: o service define a interface do repositório que precisa), mantidas pequenas.
- Um recurso = um conjunto de arquivos (`x_controller.go`, `x_service.go`, `x_repository.go`, `models/x.go`). Não criar um segundo padrão de nomenclatura; o projeto mistura `transaction_*` e `transactions_repository.go`, use o que já existe no arquivo editado.
- Não criar abstrações genéricas ou camadas extras sem necessidade concreta.

## Go

- Código idiomático: `gofmt`, `go vet`, nomes curtos e claros, sem `Get` prefixando getters desnecessariamente em código novo.
- Propagar `context.Context` do request até o driver. Usar timeouts em operações de banco quando o contexto não tiver deadline.
- Erros: envolver com contexto (`fmt.Errorf("...: %w", err)`), comparar com `errors.Is` / `errors.As`. Nunca ignorar erro com `_`, nunca `panic` em fluxo de request.
- Não registrar e retornar o mesmo erro. Logar uma vez, na borda.
- Logs estruturados via `log/slog` (já configurado em `configs`). Não logar senhas, tokens, dados financeiros completos ou o corpo de request.
- Goroutines sempre com ciclo de vida definido (contexto ou canal de parada). Sem goroutines soltas.
- Preferir slices/maps pré-alocados quando o tamanho é conhecido; evitar cópias desnecessárias de structs grandes.
- Não usar `interface{}`/`any` quando um tipo concreto resolve.
- Após alterar `go.mod`, rodar `go mod tidy`.

## Validação e erros HTTP

- Validar entrada na camada de service (regras de domínio) e a forma do payload no controller. Não confiar em tags `binding:"validate"` que não estão declaradas no model.
- `ObjectID` inválido em path ou body: 400. Recurso inexistente: 404. Falha de validação de negócio: 422 com erros por campo (`fields: [{field, message}]`). Erro interno: 500 com mensagem genérica; detalhe só no log.
- Não vazar mensagens internas do driver ou stack traces na resposta.
- Limitar tamanho do body (`http.MaxBytesReader` ou middleware) e paginar listagens. Listagens sem limite são proibidas em código novo; defina `limit` máximo.

## Segurança

- Nunca commitar segredos. `.env` é local; mudanças de configuração vão para `.env.example` sem valores reais.
- Não montar filtros a partir de strings do usuário. Use `bson.M`/`bson.D` com valores tipados; para busca textual, use `$regex` com `regexp.QuoteMeta` e nunca operadores (`$where`, `$function`) vindos do cliente.
- Escopo por usuário: toda leitura, atualização e remoção deve filtrar por dono (`user_id`). Nunca buscar só por `_id`.
- Senhas: hash com `bcrypt` (ou `argon2id`) antes de persistir. Nunca armazenar em texto puro e nunca retornar o hash. O cadastro de usuário atual grava senha em texto e deve ser corrigido sempre que o código de usuário for tocado.
- Autenticação: qualquer rota de lançamento ou categoria precisa de autenticação real (ex.: JWT assinado validado por middleware). Não aceitar `user_id` do cliente como identidade; ele deve vir do token.
- Não confiar em `user_id`, `category_id` ou valores financeiros do body sem verificar propriedade e existência.
- Valores monetários: não usar `float64` para dinheiro persistido ou calculado. Armazenar em centavos (`int64`) ou `decimal` equivalente, e arredondar com regra explícita.
- Ao criar endpoints com CORS, manter origens explícitas; sem `AllowOrigins: *` com credenciais.
- Dependências: preferir bibliotecas mantidas; não adicionar pacote sem justificativa.

## MongoDB

- Índices explícitos, criados na inicialização ou por migração, nunca implicitamente. Índices de consulta frequente (ex.: `user_id` + `transaction_date`, `user_id` + `category_id`) devem existir.
- Usar `_id` `bson.ObjectID` no domínio; converter com `bson.ObjectIDFromHex` na borda e rejeitar hex inválido antes de consultar.
- Escritas de múltiplos documentos que devem ser atômicas: usar transação (`session.WithTransaction`) quando o MongoDB estiver em replica set. O `compose.yaml` atual roda standalone; não assumir transação sem ajustar o ambiente.
- Operações de atualização usam `$set` com campos explícitos; nunca substituir o documento inteiro a partir do body sem filtrar campos gerados pelo servidor (`_id`, `user_id`, `created_at`).
- Datas em `time.Time` em UTC. Não salvar strings de data como tipo de dado de domínio.
- Não usar `omitempty` em campos que podem legitimamente ser zero (ex.: `0` parcelas, `false`), pois o zero some do documento.
- Preferir projeção (`options.Find().SetProjection`) para não trafegar campos desnecessários, incluindo nunca projetar hash de senha.
- Usar `defer cursor.Close(ctx)` e checar `cursor.Err()` após iterar.
- Nomes de coleção e campos em snake_case, consistentes com o que já existe.

## Testes e verificação

- Antes de entregar qualquer mudança: `gofmt -l .` vazio, `go vet ./...`, `go build ./...`. Esses checks são obrigatórios.
- Lógica de domínio (cálculo de parcelas, validações, arredondamento) deve ter teste unitário com tabela de casos, incluindo limites e erros.
- Repositórios: testar contra MongoDB real (ex.: container do `compose.yaml`) ou via `testcontainers`; não mockar o driver.
- Testes determinísticos: injetar relógio para datas, sem depender da hora atual.
- Não escrever testes que apenas repetem a implementação.
- Testes com `go test -race ./...` quando houver concorrência.

## Padrões de código existentes

- Manter o mesmo estilo de comentários do arquivo editado (o projeto usa comentários em português).
- Mensagens de erro para cliente em português, consistentes com as já existentes em `response`/`controllers`.
- Não deixar código comentado, `TODO` sem issue, ou funções não usadas.
- Antes de renomear símbolo exportado, localizar todas as referências.

## Commits

Seguir [Conventional Commits](https://www.conventionalcommits.org/pt-br/v1.0.0/).

Formato:

```
<tipo>(<escopo>): <descrição>

<corpo opcional>

<rodapé opcional>
```

- **Tipos permitidos**: `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `build`, `ci`, `chore`, `style`, `revert`.
- **Escopo** é o recurso ou camada afetada, em minúsculas: `transaction`, `category`, `user`, `repository`, `config`, `docker`, `deps`. Omitir só quando a mudança for transversal.
- **Descrição**: modo imperativo, em português, minúscula no início, sem ponto final, até 72 caracteres. Ex.: `feat(transaction): adiciona parcelamento com arredondamento em centavos`.
- **Corpo**: obrigatório quando a mudança não é óbvia pelo diff. Explicar o motivo, não o que foi feito linha a linha. Quebrar linhas em até 72 caracteres.
- **Breaking change**: adicionar rodapé `BREAKING CHANGE: <o que quebrou e como migrar>` ou `!` após o escopo (`feat(transaction)!: ...`).
- **Rodapé**: referências a issues no formato `Refs: #123`.
- **Uma mudança lógica por commit**. Não misturar refatoração com correção de bug ou nova funcionalidade no mesmo commit.
- Cada commit deve compilar e passar em `gofmt`, `go vet` e `go build`. Não commitar código quebrado.
- Não usar mensagens genéricas como `wip`, `ajustes`, `fix`, `update`, `commit`. Se a mudança não cabe em uma descrição clara, separe em commits.
- Nunca commitar `.env`, binários, `tmp/`, segredos ou dados locais do MongoDB. Conferir `git status` antes de commitar.
- Não reescrever commits já publicados (`push --force`) sem autorização explícita.

## Entrega

- Responder em português.
- Listar os comandos de verificação executados e seus resultados.
- Se algo não puder ser verificado no ambiente, dizer explicitamente.
