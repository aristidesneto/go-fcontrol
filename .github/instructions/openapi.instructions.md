---
name: "OpenAPI"
description: "Use ao criar ou alterar rotas, payloads, respostas ou status em openapi.yaml."
applyTo: "openapi.yaml"
---

# OpenAPI

A `openapi.yaml` é o contrato consumido pelo frontend. Siga a seção "OpenAPI" do `AGENTS.md`.

- Toda mudança de rota, payload, response, status, query param ou campo atualiza este arquivo na mesma alteração.
- Descreva o comportamento real do código. Divergência conhecida fica anotada na descrição.
- Reutilize `components/schemas`, `components/responses` e `components/parameters` existentes.
- Campos gerados pelo servidor são marcados como "Gerado pelo servidor".
- Dinheiro: `integer` `int64` com sufixo `_cents`.
- Validar o YAML antes de concluir.
