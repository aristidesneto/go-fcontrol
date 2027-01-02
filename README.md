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

Antes de importar faturas, aplique as migrations pendentes, incluindo `00010_create_credit_card_import_identities.sql`, no banco usado pela API:

```bash
make migrate-up DATABASE_URL='postgres://fcontrol:fcontrol@localhost:5432/fcontrol?sslmode=disable'
make migrate-status DATABASE_URL='postgres://fcontrol:fcontrol@localhost:5432/fcontrol?sslmode=disable'
```

Adapte a URL ao ambiente. A migration guarda o vínculo entre a identidade externa da compra e o lançamento; não é aplicada automaticamente pela API.

## Autenticação

- `POST /api/auth/login` valida e-mail e senha. Retorna `access_token` (JWT, válido por 15 minutos) no corpo e grava o refresh token (30 dias) em cookie `HttpOnly` restrito a `/api/auth`.
- `POST /api/auth/refresh` rotaciona o refresh token. Reuso de um token já rotacionado revoga toda a família de sessões.
- `POST /api/auth/logout` revoga a sessão atual.
- `GET /api/auth/me` retorna o usuário autenticado.
- Rotas de categoria, cartão e lançamento exigem `Authorization: Bearer <access_token>`. A identidade vem do token: `user_id` não é aceito no body nem na query.
- Cadastro de usuário (`POST /api/user/register`) é público.
- Refresh tokens expirados são removidos por uma rotina em background, na inicialização e a cada hora (`main.go`).

## Endpoints

 Em geral, respostas com corpo são JSON: sucesso costuma usar `{ "message": "...", "data": ... }`, enquanto erros usam `{ "error": "..." }`; validações de negócio podem acrescentar `fields` com objetos `{ "field": "...", "message": "..." }`. A raiz retorna somente `message`, e exclusões e logout bem-sucedidos retornam `204` sem corpo. Entrada malformada normalmente retorna `400`, autenticação inválida `401`, recurso não encontrado `404` e validação de negócio `422`; a exclusão de cartão em uso retorna `409`. O tratamento depende da rota: na importação, cartão ou categoria inexistente, de outro usuário ou incompatível gera `422`, sem revelar sua existência. Consulte códigos e corpos específicos em `openapi.yaml`.

| Método | Caminho | Auth | Descrição |
| --- | --- | --- | --- |
| `GET` | `/` | não | Mensagem de boas-vindas |
| `POST` | `/api/user/register` | não | Cadastra usuário (`name`, `email`, `password`) |
| `POST` | `/api/auth/login` | não | Login; retorna `access_token` |
| `POST` | `/api/auth/refresh` | cookie | Rotaciona o refresh token |
| `POST` | `/api/auth/logout` | cookie | Revoga a sessão |
| `GET` | `/api/auth/me` | sim | Usuário autenticado |
| `GET` | `/api/category/all` | sim | Lista categorias (filtros `name`, `type`) |
| `POST` | `/api/category` | sim | Cria categoria |
| `PUT` | `/api/category/:id` | sim | Atualiza categoria |
| `DELETE` | `/api/category/:id` | sim | Remove categoria |
 | `GET` | `/api/credit-card` | sim | Lista cartões do usuário |
 | `GET` | `/api/credit-card/summary` | sim | Resumo mensal e limite dos cartões |
 | `GET` | `/api/credit-card/:id` | sim | Busca cartão |
 | `GET` | `/api/credit-card/:id/invoice` | sim | Consulta fatura e página de parcelas |
 | `PATCH` | `/api/credit-card/:id/invoice` | sim | Marca ou desfaz o pagamento da fatura |
 | `POST` | `/api/credit-card/:id/import` | sim | Prévia ou importação de fatura CSV |
| `POST` | `/api/credit-card` | sim | Cria cartão |
| `PUT` | `/api/credit-card/:id` | sim | Atualiza cartão |
| `DELETE` | `/api/credit-card/:id` | sim | Remove cartão |
| `GET` | `/api/transaction` | sim | Lista lançamentos (filtros de mês, tipo, categoria e nome) |
| `GET` | `/api/transaction/:id` | sim | Busca lançamento com suas parcelas |
| `POST` | `/api/transaction` | sim | Cria lançamento, à vista ou parcelado |
 | `PUT` | `/api/transaction/:id` | sim | Atualiza lançamento e recalcula parcelas |
 | `PATCH` | `/api/transaction/:id/installments/:number` | sim | Marca ou desfaz o pagamento de uma parcela ou fatura |
 | `DELETE` | `/api/transaction/:id` | sim | Remove lançamento |
| `GET` | `/api/dashboard/summary` | sim | Resumo do mês para o dashboard (`month`, `due_days`) |

### Modelo de lançamento

- Valores monetários são inteiros em centavos: `amount_cents` (ex.: `10000` = R$ 100,00). Não há ponto flutuante no contrato.
- IDs são UUID.
- `type`: `income` (receita) ou `expense` (despesa). `transfer` existe no enum, mas a criação aceita apenas `income` e `expense`.
- `payment_method`: `cash`, `bank_transfer`, `credit_card`, `debit_card` ou `pix`.
 - `installment_count` omitido, `0` ou `1` gera uma parcela; de `2` a `360` gera esse número de parcelas. Dinheiro (`cash`) não aceita parcelamento. O total em centavos é dividido igualmente, com o resto na última parcela. Todo lançamento retorna o array `installments` completo.
 - Sem cartão, `due_date` é obrigatório e determina o primeiro vencimento. Com `payment_method: credit_card`, `credit_card_id` é obrigatório e deve ser um cartão do usuário; o servidor calcula o vencimento e ignora `due_date` enviado. Com outras formas, `credit_card_id` e `invoice_month` são rejeitados. A categoria deve pertencer ao usuário e ter o mesmo tipo do lançamento.
 - `invoice_month` (`YYYY-MM`) é o mês de vencimento da primeira fatura e é opcional com cartão, inclusive para lançamentos retroativos. Sem ele, a fatura é calculada pela data da compra e pelo fechamento: compra no dia do fechamento ou depois entra na fatura seguinte. O vencimento cai no mês do fechamento quando `due_day` é maior que `closing_day`; caso contrário, no mês seguinte. Dias inexistentes usam o último dia do mês.
 - Uma recorrência mensal (`is_recurring`) cria lançamentos separados com o mesmo `recurrence_id`, até `recurrence_end` inclusive ou, sem data final, 60 ocorrências. Não aceita parcelamento nem `invoice_month` explícito; exclusão aceita `scope=one`, `future` ou `all`. A edição altera apenas a ocorrência escolhida e preserva pagamentos das parcelas pelo número.

### Listagem de lançamentos

`GET /api/transaction` aceita os parâmetros de query abaixo. Sem parâmetros, retorna despesas do mês atual (fuso `America/Sao_Paulo`).

| Parâmetro | Valores | Padrão |
| --- | --- | --- |
| `month` | `YYYY-MM` | mês atual |
| `type` | `expense`, `income`, `all` | `expense` |
| `category_id` | UUID de categoria do usuário | sem filtro |
| `name` | busca parcial, sem diferenciar maiúsculas, na descrição | sem filtro |

### Faturas e pagamentos

- `GET /api/credit-card/summary?month=YYYY-MM` mostra, por cartão, totais e status da fatura (`empty`, `unpaid`, `partial` ou `paid`) e limite usado/disponível. O mês padrão é o atual em `America/Sao_Paulo`. O limite usado soma parcelas não pagas das faturas a partir do mês atual, inclusive futuras, independentemente do mês consultado; parcelas vencidas em meses anteriores não entram. O disponível pode ser negativo ou `null` se não houver limite.
- `GET /api/credit-card/:id/invoice?month=YYYY-MM&page=1&page_size=50` retorna o cabeçalho da fatura e uma página de parcelas. `month` usa o mês atual por padrão; `page` começa em 1 e `page_size` vai de 1 a 100 (padrão 50). Os totais e `pagination.total_items` abrangem a fatura inteira, não só a página.
- `PATCH /api/credit-card/:id/invoice?month=YYYY-MM` aceita `{"paid_date":"2026-12-15"}` (data civil `YYYY-MM-DD`); `null` ou campo ausente desfaz o pagamento. A alteração atinge todas as parcelas do cartão naquela fatura; uma fatura sem parcelas retorna `422`. Não existe registro separado de fatura: o status é derivado das parcelas.
- `PATCH /api/transaction/:id/installments/:number` aceita `{"paid_date":"2026-12-15T12:00:00Z"}` ou `null` para desfazer. Sem cartão, altera somente a parcela escolhida; com cartão, altera todas as parcelas do mesmo cartão e mês de fatura, inclusive de outros lançamentos. A parcela 1 também existe em lançamento à vista.

### Importação de fatura de cartão

`POST /api/credit-card/:id/import` é protegido por `Authorization: Bearer <access_token>` e recebe `multipart/form-data`. O cartão da rota e a categoria de **despesa** devem pertencer ao usuário autenticado. A categoria é aplicada apenas às compras novas; as existentes mantêm sua categoria.

| Campo multipart | Obrigatório | Descrição |
| --- | --- | --- |
| `file` | sim | Arquivo CSV UTF-8, com cabeçalho e de 1 a 500 linhas de dados |
| `category_id` | sim | UUID da categoria de despesa do usuário |
| `invoice_month` | sim | Mês de vencimento da fatura importada, `YYYY-MM` |
| `dry_run` | não | `true` para prévia, padrão quando omitido; `false` confirma |

O corpo multipart inteiro, incluindo campos e delimitadores, pode ter no máximo **1 MiB**. O CSV usa ponto e vírgula e exige as primeiras sete colunas abaixo, na ordem exata. Pode incluir consecutivamente `purchase_id`, `transaction_id` e `action`, totalizando 7, 8, 9 ou 10 colunas. Cada linha deve ter o mesmo número de campos do cabeçalho; inclua campos opcionais anteriores vazios para usar um posterior.

| Coluna | Conteúdo |
| --- | --- |
| `purchase_date` | Data da compra, `YYYY-MM-DD` |
| `description` | Descrição obrigatória |
| `installment` | Número da parcela na fatura, de 1 a 360 e não maior que o total |
| `total_installments` | Quantidade total, de 1 a 360; use `1;1` para parcela única |
| `amount` | Valor positivo da parcela em reais, com até duas casas decimais separadas por vírgula, sem separador de milhar |
| `purchase_total_amount` | Total positivo da compra nos mesmos moldes; obrigatório para parceladas. Na parcela única, pode ficar vazio ou ser igual a `amount` |
| `purchase_reference` | Opcional; quando preenchido, deve ser o mês da fatura `YYYY-MM` igual a `invoice_month`. Não é identificador da compra |
| `purchase_id` | Opcional; identificador estável da compra fornecido pelo cliente, de até 128 caracteres, isolado por usuário e cartão |
| `transaction_id` | Opcional; UUID de lançamento existente do mesmo usuário e cartão para confirmar um vínculo compatível |
| `action` | Opcional; vazio ou `new` para declarar uma compra nova distinta. Não combine `new` com `transaction_id` ou com `purchase_id` já vinculado |

Os valores são convertidos exatamente para centavos. Para gerar parcelas novas, divide-se o total em centavos pela quantidade e o resto fica na última: R$ 100,00 em 3 parcelas resulta em R$ 33,33, R$ 33,33 e R$ 33,34. A parcela indicada no CSV recebe o valor informado pelo banco, mesmo que a distribuição do centavo seja outra; a diferença sai da última parcela em aberto e não importada, e a soma continua igual ao total. Parcela paga com valor diferente, ou sem parcela em aberto para absorver a diferença, gera `review`. O mês informado é o da parcela indicada, não necessariamente o da primeira. Ao criar a compra, as demais parcelas também são criadas nos meses correspondentes, inclusive as anteriores, que ficam em aberto; nenhuma é automaticamente marcada como paga.

#### Prévia, conciliação e confirmação

1. Envie o CSV com `dry_run=true` ou sem o campo. A prévia retorna `200` e não grava. Em `data`, examine `transactions`, `lines` e `has_conflicts`: cada linha tem número físico (`line`, cabeçalho na linha 1), `status` (`new`, `existing` ou `review`), `candidates` e, quando aplicável, `transaction_id` e `message`.
2. Use o mesmo `purchase_id` nas faturas da mesma compra parcelada. Uma identidade já vinculada a dados compatíveis permite reenviar a mesma fatura ou importar outra parcela sem criar uma nova compra. Categoria e pagamentos, inclusive de fatura já paga, são preservados; o valor de parcela em aberto segue o CSV. Alterações incompatíveis exigem correção, não são sobrescritas.
3. Uma linha `review` exige análise. Mesmo uma única candidata exata sem identidade vinculada exige escolha explícita: acrescente `transaction_id` com o UUID escolhido em `candidates` para vincular uma compra compatível, ou use `action=new` se for realmente outra compra. Linhas indistinguíveis no mesmo lote também exigem distinção explícita; use identidades diferentes para compras diferentes. Não assuma que linhas iguais representam a mesma compra.
4. Refaça a prévia depois de corrigir o CSV. Com `dry_run=false`, a conciliação é revalidada sob bloqueio por usuário e cartão e todo o lote é gravado em uma transação. Sucesso retorna `201`; `review` sem resolução, identidade incompatível ou outra falha de validação retorna `422` com `fields` e não grava nenhuma linha. Arquivo, mês, valores, parcelas e titularidade também são validados. Multipart inválido, campos obrigatórios ausentes, UUID ou `dry_run` inválido e corpo acima de 1 MiB retornam `400`; token ausente ou inválido retorna `401`. A prévia pode retornar `200` com `has_conflicts=true`; isso não é confirmação.

Por exemplo, para vincular uma candidata, acrescente as colunas em ordem e substitua o UUID pelo recebido na prévia:

```csv
purchase_date;description;installment;total_installments;amount;purchase_total_amount;purchase_reference;purchase_id;transaction_id
2026-09-03;Compra exemplo;2;10;10,00;100,00;2026-11;;0195f3a2-7c1e-7b00-8000-00000000c001
```

Para declarar outra compra, em vez de vincular a candidata:

```csv
purchase_date;description;installment;total_installments;amount;purchase_total_amount;purchase_reference;purchase_id;transaction_id;action
2026-09-03;Compra exemplo;2;10;10,00;100,00;2026-11;;;new
```

#### Exemplo de duas faturas fictícias

Após login, defina `TOKEN`, `CARD_ID` e `CATEGORY_ID` no shell com o access token e os UUIDs de um cartão e de uma categoria de despesa do próprio usuário. O exemplo importa a segunda parcela em novembro e a terceira em dezembro; a primeira, de outubro, será criada em aberto. Os arquivos e a identidade abaixo são fictícios:

```bash
cat > fatura-novembro.csv <<'CSV'
purchase_date;description;installment;total_installments;amount;purchase_total_amount;purchase_reference;purchase_id
2026-10-05;Compra fictícia;2;3;33,33;100,00;2026-11;compra-ficticia-001
CSV
cat > fatura-dezembro.csv <<'CSV'
purchase_date;description;installment;total_installments;amount;purchase_total_amount;purchase_reference;purchase_id
2026-10-05;Compra fictícia;3;3;33,34;100,00;2026-12;compra-ficticia-001
CSV

# Prévia de novembro: examine lines e has_conflicts antes de confirmar.
curl -X POST "http://localhost:8080/api/credit-card/$CARD_ID/import" \
  -H "Authorization: Bearer $TOKEN" \
  -F "category_id=$CATEGORY_ID" -F 'invoice_month=2026-11' \
  -F 'dry_run=true' -F 'file=@fatura-novembro.csv;type=text/csv'
```

Após resolver eventuais conflitos no arquivo e rever a prévia, confirme novembro:

```bash
curl -X POST "http://localhost:8080/api/credit-card/$CARD_ID/import" \
  -H "Authorization: Bearer $TOKEN" \
  -F "category_id=$CATEGORY_ID" -F 'invoice_month=2026-11' \
  -F 'dry_run=false' -F 'file=@fatura-novembro.csv;type=text/csv'
```

Em seguida faça a prévia de dezembro. Se a compra de novembro foi confirmada e os dados permanecem compatíveis, a identidade estável permite reconhecê-la:

```bash
curl -X POST "http://localhost:8080/api/credit-card/$CARD_ID/import" \
  -H "Authorization: Bearer $TOKEN" \
  -F "category_id=$CATEGORY_ID" -F 'invoice_month=2026-12' \
  -F 'dry_run=true' -F 'file=@fatura-dezembro.csv;type=text/csv'
```

Depois de conferir a resposta e resolver possíveis conflitos, confirme dezembro:

```bash
curl -X POST "http://localhost:8080/api/credit-card/$CARD_ID/import" \
  -H "Authorization: Bearer $TOKEN" \
  -F "category_id=$CATEGORY_ID" -F 'invoice_month=2026-12' \
  -F 'dry_run=false' -F 'file=@fatura-dezembro.csv;type=text/csv'
```

### Resumo do dashboard

`GET /api/dashboard/summary` devolve tudo que a tela inicial precisa em uma chamada: `totals` (receita, despesa e saldo do mês), `due_soon` (despesas não pagas com vencimento na janela, com até 5 `items` em ordem de vencimento), `monthly` (12 meses até o mês de referência), `expenses_by_category` (com a cor da própria categoria) e `recent_transactions` (até 5 lançamentos).

| Parâmetro | Valores | Padrão |
| --- | --- | --- |
| `month` | `YYYY-MM` | mês atual (`America/Sao_Paulo`) |
| `due_days` | inteiro entre `0` e `365` | `7` |

 - Competência igual à de `GET /api/transaction`: cartão entra pela fatura (`invoice_month`); sem cartão, cada parcela entra no mês do seu vencimento. Todo lançamento tem ao menos a parcela 1, inclusive à vista.
 - `totals`, `monthly` e `expenses_by_category` somam o valor da parcela no mês. `recent_transactions` e `GET /api/transaction` mostram o valor total do lançamento. `due_soon` conta parcelas de despesas em aberto individualmente, de hoje até hoje + `due_days`, inclusive.
 - "Hoje" é a data do servidor no fuso `America/Sao_Paulo`, não a do navegador.
- Índices usados pelas consultas: `transactions (user_id, transaction_date)`, `installments (user_id, invoice_month)` e a chave primária de `installments`.

## Exemplos

```bash
# 1. Cadastrar usuário
curl -X POST http://localhost:8080/api/user/register \
  -H "Content-Type: application/json" \
  -d '{"name":"Ana","email":"ana@example.com","password":"senha-forte-123"}'

# 2. Login: pega o access_token e grava o refresh token em cookies.txt
curl -c cookies.txt -X POST http://localhost:8080/api/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"ana@example.com","password":"senha-forte-123"}'

# 3. Criar categoria (substitua TOKEN pelo access_token)
curl -X POST http://localhost:8080/api/category \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"name":"Alimentação","color":"#ff8800","type":"expense"}'

# 4. Listar despesas do mês atual
curl -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/transaction

# 5. Despesa parcelada em 3x, no cartão, com categoria da etapa 3
curl -X POST http://localhost:8080/api/transaction \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
   -d '{"category_id":"<uuid-da-categoria>","type":"expense","amount_cents":10000,"description":"Notebook","payment_method":"credit_card","credit_card_id":"<uuid-do-cartao>","transaction_date":"2026-12-24T12:00:00Z","installment_count":3}'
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

 - **Listagens:** categorias e lançamentos retornam no máximo 500 itens e cartões, 100, sem paginação. A consulta de itens da fatura, por sua vez, é paginada.
- **Transferências:** `TransferTransaction` existe no modelo, mas a criação só aceita `income` e `expense`.
- **Credenciais do `compose.yaml`:** usuário e senha do PostgreSQL são fixos e servem apenas para desenvolvimento.
