
# Cores para saída
GREEN=\033[0;32m
NC=\033[0m # No Color

.PHONY: up migrate-up migrate-down migrate-status migrate-create

DATABASE_URL ?= postgres://fcontrol:fcontrol@localhost:5432/fcontrol?sslmode=disable
GOOSE=go tool goose -dir migrations postgres "$(DATABASE_URL)"
SEED=go tool goose -dir seeds -no-versioning postgres "$(DATABASE_URL)"

build:
	@echo "${GREEN}Construindo a imagem...${NC}"
	go build -o fcontrol .

up:
	@echo "${GREEN}Iniciando os containers...${NC}"
	docker compose up -d

down:
	@echo "${GREEN}Parando os containers...${NC}"
	docker compose down

logs:
	@echo "${GREEN}Mostrando os logs...${NC}"
	docker compose logs -f

migrate-up:
	$(GOOSE) up

migrate-down:
	$(GOOSE) down

migrate-status:
	$(GOOSE) status

seed-reset:
	$(SEED) reset

seed:
	$(SEED) up

# Pede a senha sem eco e imprime o hash bcrypt para colar em um seed.
hash:
	@printf 'Senha: '; stty -echo 2>/dev/null; read -r pw; stty echo 2>/dev/null; echo; \
	printf '%s' "$$pw" | go run ./cmd/hashpassword

# Uso: make migrate-create name=create_users
migrate-create:
	go tool goose -dir migrations create $(name) sql

sync-bruno-openapi:
	@echo "${GREEN}Sincronizando com o Bruno OpenAPI...${NC}"
	npx @brpaz/bruno-openapi-sync sync --spec ./openapi.yaml --output /home/aristides/Documentos/bruno/FControl-API
