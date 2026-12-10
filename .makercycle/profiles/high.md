# Perfil de Esforço `high`

Inclui tudo do nível `medium` (estrutura do plano, `Arquivos:` por Task e escopo de escrita) com as regras adicionais abaixo.

## Metadados

As três primeiras linhas de `.makercycle/state/PLAN.md` são, nesta ordem:

1. `UI_SKILL: REQUIRED` ou `UI_SKILL: NONE`
2. `HUMANIZER: REQUIRED` ou `HUMANIZER: NONE`
3. `PLAN_EFFORT: high`

## Seções obrigatórias do PLAN.md (nesta ordem)

1. `## Motivo e Contexto` — por que a mudança existe e qual problema resolve.
2. `## Requisitos e Cenários` — requisitos e cenários (Happy Path, Edge Cases, Error Handling) que a entrega cobre.
3. `## Abordagem Técnica` — decisões de design, estruturas e assinaturas exatas.
4. `## Impacto de Regressão` — módulos existentes afetados e testes regressivos que os protegem.
5. `## Tasks` — passos atômicos, conforme o formato abaixo.

## Formato de cada Task

```
### Task N: <título>

**Arquivos:**
- `caminho/do/arquivo1`
- `caminho/do/arquivo2`

- [ ] Passo 1: ...
- [ ] Verificação: <comando ou teste que prova a Task>
```

- A lista `**Arquivos:**` deve conter **todos** os arquivos a criar ou modificar na Task; use um caminho por item, entre crases.
- Cada Task traz critérios de verificação (testes ou comandos) que o MAKER consegue executar.
- Aviso ao planejador: o MAKER poderá **ler** qualquer arquivo do repositório, mas só poderá **escrever** nos arquivos listados em `Arquivos:` da Task em execução. Arquivo omitido da lista não poderá ser alterado.

## Regras adicionais do nível `high`

- **Limite de arquivos:** nenhuma Task pode listar mais de {{MC_PLAN_MAX_FILES}} arquivos em `Arquivos:`; divida Tasks maiores em Tasks menores. O CRITIC reprova o plano que violar o limite.
- **Dependências entre Tasks:** declare explicitamente, em cada Task, de quais Tasks anteriores ela depende (ou `Dependências: nenhuma`).
