---
name: makercycle
description: "Use quando o usuário pedir para rodar o makercycle (ciclo PLAN, CHALLENGE, MAKE, VERIFY e GATE), abrir uma demanda nova com -task e -ref, retomar um ciclo interrompido ou ver progresso e custo de uma execução. Faz a triagem antes de gastar tokens, ajuda a escrever a referência, executa o ciclo sem polling e orienta a recuperação depois de uma falha."
license: Apache-2.0
---

# makercycle

O `makercycle` roda um ciclo fechado de engenharia com vários agentes: **E1 PLAN**, **E2 CHALLENGE**, **E3 MAKE**, **E4 VERIFY** e **E5 GATE**. Cada execução custa tokens. Seu trabalho é entregar ao ciclo um pedido bem definido e acompanhar o resultado sem gastar tokens à toa.

Este arquivo cobre cinco coisas: a triagem antes do ciclo, como montar a referência (`-ref`), como escolher esforço e flags, como acompanhar sem *polling* e como se recuperar de uma falha.

## 1. Triagem de pré-ciclo

Faça isto antes de qualquer `makercycle -task`. Não custa tokens de agente.

1. Rode `git status`. Se houver arquivos alterados que não têm relação com o pedido, avise o usuário antes de começar. O ciclo altera o código e esses arquivos se misturariam ao diff.
2. Confira o `.gitignore`. `.makercycle/config/secrets.env` e os envs pessoais precisam estar ignorados. Se não estiverem, avise e não prossiga até o usuário decidir.
3. Se a pasta `.makercycle/` não existir, rode `makercycle -init` primeiro. Ele cria os contratos dos agentes, o `models.env`, a stack e esta skill nas pastas das ferramentas. Sem terminal interativo, use `-yes`, que aceita as propostas e imprime o que fez, instalações incluídas: `makercycle -init -yes` (ou `makercycle -setup -yes`). Para escolher você mesmo uma opção de execução, acrescente `-worktree`, `-graph` ou `-knowledge-graph` (ou `=false`, como em `-graph=false`); ela é gravada no projeto.
4. Projeto novo (diretório vazio): pergunte a stack e o banco ao usuário e rode `makercycle -init -yes -stack <preset> -db <banco>`. `-stack` aceita `go`, `node-api`, `node-front`, `python` e `rust`; `-db` aceita `postgres`, `sqlite`, `mysql`, `mongodb` e `none`. O comando cria o repositório git com o primeiro commit e o contexto inicial, sem gastar tokens. A primeira demanda é a que o resumo imprime: `makercycle -task "Criar a estrutura inicial em <stack> com <banco>: um exemplo funcional e um teste de fumaça"`.
5. Chaves de API só vão para a home com o "sim" do usuário: pergunte antes e então rode `makercycle -save-global-keys`. O `-yes` não exporta chaves.
6. Valide as premissas que o usuário citou antes de gravá-las numa referência: CLIs instaladas, `MC_TEST_CMD` em `.makercycle/config/project.env`, caminhos de arquivo. Uma premissa errada na referência vira um plano errado, e você só descobre na E2 ou depois.

## 2. Co-criação da referência

Um pedido vago ("melhora o relatório") gera um plano vago. Quando não houver `-ref` e o escopo tiver mais de 2 arquivos ou uma regra de negócio nova, **não dispare `-task` direto**. Monte a referência primeiro:

1. Rascunhe o documento com estes títulos exatos:
   - `## Objetivo`
   - `## Escopo / Arquivos prováveis`
   - `## Fora de escopo`
   - `## Critérios de aceite`
2. Valide o rascunho com o usuário em **no máximo 2 perguntas curtas**. Pergunte só o que muda o escopo.
3. Salve em `docs/references/<slug>.md` (ou no diretório de docs do projeto, se `MC_DOCS_DIR` for outro).
4. Só então execute:

```bash
makercycle -task "Título curto da demanda" -ref <slug>.md
```

Se o usuário já trouxe um `-ref` ou um PRD, faça um sanity check técnico antes de iniciar: os arquivos citados existem, os comandos de teste rodam, os critérios de aceite são verificáveis. Corrija o que estiver errado e avise.

Quem trabalha direto no terminal, sem assistente, pode usar `makercycle -refine -task "ideia"`. Ele faz até 3 perguntas, grava a referência em `docs/references/` e oferece iniciar o ciclo.

Pedidos pequenos (um bugfix de um arquivo, um ajuste pontual) dispensam a referência. Use `-task` direto.

### Dúvida entre alternativas

Se o usuário está entre dois ou mais caminhos para a mesma coisa, ofereça a comparação: um ciclo completo por alternativa, matriz de decisão e ciclo final da vencedora. Ela custa cerca de um ciclo por alternativa, então diga isso e peça o "sim" antes.

Monte a referência com estes títulos:

```markdown
## Alternativas

### A: nome
descrição

### B: nome
descrição

## Objetivo da comparação
o que a escolha precisa atender

## Simulações
- fumaca: comando que exercita a alternativa (melhor: menor)

## Critérios de decisão
- correcao: 40
```

Só `## Alternativas` é obrigatória. Não invente pesos: omita os critérios quando o usuário não os pediu.

Sem terminal interativo, a detecção para com erro. Use `-compare-only`, que para no relatório, mostre o `RESUMO.md` ao usuário e implemente a escolha dele:

```bash
makercycle -task "Título curto" -ref <slug>.md -compare -compare-only -yes -sim "fumaca: comando"
makercycle -decide B
```

Antes de rodar, mostre ao usuário o custo e os comandos das simulações e espere o aceite. Sem terminal, as simulações de `## Simulações` são recusadas: passe só as que ele aprovou, com `-sim`, ou omita a flag se não houver nenhuma.

O resultado fica em `<docs>/comparisons/<id>/`. Para rodar a demanda ignorando a lista, use `-no-compare`.

## 3. Esforço e flags

Defina o esforço do planejamento em `.makercycle/config/models.env` ou `project.env` com `MC_PLAN_EFFORT`:

| Valor | Quando usar |
| :--- | :--- |
| `MC_PLAN_EFFORT=low` | Bugfix ou ajuste pontual. É o padrão. |
| `MC_PLAN_EFFORT=medium` | Mudança que toca de 3 a 8 arquivos. |
| `MC_PLAN_EFFORT=high` | Arquitetura, código legado ou impacto amplo. |

No `high`, use também `-graph` e/ou `-knowledge-graph` se o grafo estiver configurado em `project.env`. Se o projeto já liga o grafo e a tarefa for trivial, `-graph=false` economiza tokens só naquela execução. Eles geram um mapa de impacto e um mapa de conhecimento que o PLANNER lê antes de planejar.

Use `-manual` quando o usuário pedir para acompanhar de perto. O ciclo pausa ao fim de cada etapa e espera uma decisão, então só serve num terminal interativo. Não use `-manual` numa chamada síncrona de assistente: ela ficaria esperando para sempre.

## 4. Executar sem polling

Rode o `makercycle` numa **única chamada síncrona** com timeout estendido (um ciclo costuma levar de 10 a 40 minutos). Se o seu ambiente não permitir timeout longo, rode em background e espere o término.

**Proibido:** `sleep` mais `cat` ou `tail` em loop sobre `docs/logs/` ou `.makercycle/state/`. Esse *polling* queima tokens lendo o mesmo texto várias vezes e não adianta nada, porque o resultado só importa no fim.

O progresso chega ao humano por outros caminhos, sem passar pelo seu contexto:

- **Linhas curtas no stderr**, só quando o stdout não é um terminal. Exemplo: `[E1/5] PLAN iniciado...` e `✓ E1 PLAN concluído em 02m14s | +42.1k tokens`. Um ciclo inteiro cabe em menos de 100 tokens.
- **`.makercycle/state/PROGRESS.json`**, atualizado a cada transição. Campos: `run_id`, `demand`, `stage`, `stage_label`, `attempt`, `max_attempts`, `status` (`running`, `paused`, `done` ou `error`), `outcome`, `started_at`, `elapsed`, `tokens_in`, `tokens_out` e `log_file`. Leia esse arquivo uma vez, no fim, se precisar do desfecho.
- **Notificação do sistema** com `MC_NOTIFY="true"` (o padrão). Usa `osascript` no macOS e `notify-send` no Linux. Sem a ferramenta, não acontece nada.
- **`makercycle -watch`**, que o usuário abre em outro terminal. É Go puro, sem LLM e sem chave de API.

Se o usuário quiser acompanhar ao vivo, sugira o `makercycle -watch`. Não tente reproduzi-lo lendo arquivos.

Leia `docs/logs/` apenas quando algo falhar.

## 5. Recuperação depois de uma falha

Confira o código de saída do processo e consulte a tabela:

| Código | Significado | O que fazer |
| :--- | :--- | :--- |
| `0` | `APPROVE_MERGE`. O GATE aprovou. | Resuma o resultado e as mudanças. Não precisa de mais nada. |
| `1` | Erro fatal ou `CIRCUIT_BREAKER_TRIPPED` (limite de tentativas). | Leia o fim do log em `docs/logs/` e `.makercycle/state/VERIFY_REPORT.md`. |
| `2` | `SPEC_REVISION_REQUIRED`. O CRITIC reprovou a especificação na E2. | Leia `.makercycle/state/SPEC_REVIEW.md`, ajuste a referência e rode de novo. Não existe `DECISION.md` nesse caso. |
| `3` | `AMEND_TEST`. O GATE achou um bug num teste da E1. | Leia `.makercycle/state/DECISION.md`. A correção do teste é decisão do usuário. |
| `4` | `ESCALATE_PLANNER`. Falha estrutural. | Leia `.makercycle/state/DECISION.md` e `.makercycle/state/SECURITY_REPORT.md`. Provavelmente o plano precisa mudar. |
| `5` | Cota ou limite de tokens atingido. O estado fica em `RESUME.env`. | Espere a cota voltar e rode `makercycle -resume`. |
| `6` | Abortado pelo usuário no modo `-manual`. | Nada a corrigir. Pergunte se quer retomar. |
| `8` | Comparação sem nenhuma alternativa aprovada. | Leia o `RELATORIO.md` em `<docs>/comparisons/<id>/`, ajuste as alternativas ou a referência e compare de novo. |

Em geral, **não reinicie da Etapa 1**. Corrija os apontamentos pontuais e retome de onde parou:

- `makercycle -stage 4` refaz a verificação e o GATE depois de um ajuste manual (use `-demand <arquivo>` para apontar a demanda).
- `makercycle -resume` continua a partir do checkpoint salvo, no código `5` ou depois de um `[s]` no `-manual`. Não combine `-resume` com `-task`, `-demand` ou `-stage`.

## 6. Custo e desempenho

Quando o usuário pedir um resumo de custo, tempo ou taxa de sucesso, leia `.makercycle/telemetry/TELEMETRY.md`. Ele já traz os totais por etapa e por demanda. Os CSVs da mesma pasta são a fonte bruta, e você não precisa abri-los.

## Regras rápidas

- Triagem primeiro. Referência para escopo grande. `-task` direto para ajuste pequeno.
- Uma chamada síncrona. Nada de `sleep` em loop.
- Progresso para o humano: stderr, `PROGRESS.json`, `MC_NOTIFY` e `makercycle -watch`.
- Falhou? Código de saída, depois o arquivo certo da tabela, depois `-stage 4` ou `-resume`.
- Nunca grave chaves de API em `models.env` ou `project.env`. O lugar delas é `.makercycle/config/secrets.env`.
