# Configuração

[Voltar ao README](../../../README.pt-BR.md)

## Personalização de Modelos

Os clientes de CLI, modelos e parâmetros de cada agente são centralizados e personalizáveis no arquivo:

📁 **`.makercycle/config/models.env`**

Esse arquivo é lido automaticamente na inicialização do `makercycle` e pode ser versionado no repositório com as preferências do projeto.

### Variáveis de Configuração por Agente

Cada agente possui variáveis dedicadas para configurar o cliente de CLI (`_BIN`), o modelo (`_MODEL`), argumentos extras de execução (`_ARGS`) e, quando aplicável, a skill utilizada (`_SKILL`):

| Etapa | Agente | Cliente / Binário | Modelo | Argumentos Extras | Skill |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 0 | `SCOUT` | `MC_SCOUT_BIN` | `MC_SCOUT_MODEL` | `MC_SCOUT_ARGS` | — |
| 1 | `PLANNER` | `MC_PLANNER_BIN` | `MC_PLANNER_MODEL` | `MC_PLANNER_ARGS` | `MC_PLANNER_SKILL` |
| 2 | `CRITIC` | `MC_CRITIC_BIN` | `MC_CRITIC_MODEL` | `MC_CRITIC_ARGS` | `MC_CRITIC_SKILL` |
| 3 | `MAKER` | `MC_MAKER_BIN` | `MC_MAKER_MODEL` | `MC_MAKER_ARGS` | — |
| 4B | `AUDITOR` | `MC_AUDITOR_BIN` | `MC_AUDITOR_MODEL` | `MC_AUDITOR_ARGS` | `MC_AUDITOR_SKILL` |
| 5 | `GATEKEEPER` | `MC_GATEKEEPER_BIN` | `MC_GATEKEEPER_MODEL` | `MC_GATEKEEPER_ARGS` | — |

Além dos agentes, o `.makercycle/config/models.env` controla variáveis globais do fluxo:
- `MC_MAX_ATTEMPTS`: Limite de tentativas no loop de correção (padrão: `3`).
- `MC_DEFAULT_DOCS_DIR`: Diretório padrão de documentação (padrão: `docs`).

### Autenticação e Fallback OmniRoute

Por padrão (`MC_AUTH_MODE="api_key"`, definido em `.makercycle/config/models.env`), os agentes se autenticam com chaves de API dos provedores que residem **exclusivamente** em `.makercycle/config/secrets.env` (ignorado pelo git, gravado com permissão `0600`), isolando os custos por projeto:
- `ANTHROPIC_API_KEY`: chave da Anthropic (`MC_API_KEY` é aceita como alias).
- `OPENAI_API_KEY`: chave da OpenAI.
- `GEMINI_API_KEY`: chave do Google Gemini.

Todas as chaves configuradas são injetadas no subprocesso de cada agente. A validação pre-flight do modo `api_key` exige ao menos uma delas (variáveis do ambiente têm precedência sobre o arquivo). O `makercycle` emite um aviso se encontrar chaves de API no `.makercycle/config/models.env` versionado.

Em caso de limite de cota ou rate limit, o `makercycle` realiza fallback transparente para o `OmniRoute`:
- `MC_OMNIROUTE_ENABLED`: Ativa o fallback automático via OmniRoute quando `true` (padrão: `false`).
- `MC_OMNIROUTE_URL`: Endereço do servidor OmniRoute (padrão: `http://localhost:20128`).
- `MC_OMNIROUTE_MODEL`: Modelo roteado via OmniRoute (padrão: `claude-sonnet-4-6`).

### Segredos e precedência de configuração

A configuração fica em três arquivos em `.makercycle/config/`:

| Arquivo | Versionado? | Conteúdo |
| :--- | :--- | :--- |
| `project.env` | sim | Stack e comandos (`MC_STACK_NAME`, `MC_TEST_CMD`, …) e configurações de docs |
| `models.env` | sim | Modelos, binários, argumentos e skills dos agentes (`MC_<AGENTE>_*`) |
| `secrets.env` | **não** (ignorado pelo git, `0600`) | Somente chaves de API |

No `makercycle -init`, o `~/.makercycle/config/secrets.env` é copiado para o projeto quando ele ainda não tem um, de modo que uma chave configurada uma vez na home vale em todo projeto novo. Os valores nunca são impressos nem registrados em log — apenas os nomes das variáveis aparecem nos avisos.

As variáveis são carregadas nesta ordem, cada camada sobrepondo as anteriores: `project.env -> models.env -> secrets.env -> variáveis exportadas no SO`. Uma variável não vazia já exportada no shell sempre vence, e um valor vazio nunca apaga o de uma camada inferior. Se um arquivo versionado ainda contiver chaves de API, o `makercycle` avisa a cada execução e pede para movê-las ao `secrets.env`.

### Chaves globais

Para configurar uma chave uma vez e reaproveitar, mande as chaves do projeto para a sua home:

```bash
makercycle -save-global-keys
```

O comando lê `.makercycle/config/secrets.env` e mescla só `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY` e `MC_API_KEY` em `~/.makercycle/config/secrets.env` (pasta `0700`, arquivo `0600`). Chaves que só existem na home são mantidas. Quando uma chave tem um valor diferente em cada lado, a home vence e o resumo a lista como conflito; `-force` substitui. Comentários e outras variáveis do arquivo do projeto não são copiados. Se o destino for um link simbólico, o comando se recusa a gravar. Chaves que ainda estão no `project.env` não são exportadas: mova-as antes para o `secrets.env`. O `-setup` e o `-init` perguntam sobre isso no fim, com "não" como padrão.

## Opções de execução

O `-setup` e o `-init` propõem estas opções e gravam o que você aceitar em `.makercycle/config/project.env`. Cada uma é independente: não há níveis nem perfis. A precedência é flag > variável exportada no SO > arquivo > desligado. O `models.env` também vence o `project.env`, então não defina essas chaves lá.

| Opção | Chave no projeto | Flag na tarefa |
| :--- | :--- | :--- |
| Isolar cada execução num worktree | `MC_ISOLATE_WORKTREE` | `-worktree` / `-worktree=false` |
| Mapear o impacto no código (CodeGraph) | `MC_GRAPH_ENABLED` | `-graph` / `-graph=false` |
| Mapear documentação e histórico (Graphify) | `MC_KNOWLEDGE_GRAPH_ENABLED` | `-knowledge-graph` / `-knowledge-graph=false` |
| Aplicar a entrega aprovada nos seus arquivos (só com worktree) | `MC_WORKTREE_APPLY_ON_APPROVE` | só chave |
| Caminhos que o ciclo nunca pode alterar | `MC_FORBIDDEN_PATHS` | só chave |

O que cada uma custa: o worktree não tem arquivos ignorados como `node_modules`, então os testes podem precisar instalá-los. Os dois grafos acrescentam contexto aos prompts, o que significa mais tokens por demanda. Uma flag na tarefa, como `-graph=false`, desliga o que o arquivo liga, sem alterar o arquivo.

### O que é um projeto "grande"

A proposta considera grande o projeto em que qualquer um destes é verdade: mais de 200 arquivos de código, mais de 20.000 linhas, ou 3 ou mais arquivos com mais de 1.000 linhas. A varredura pula pastas ocultas, `node_modules`, `vendor`, `dist`, `build`, `coverage`, `target`, arquivos minificados e arquivos acima de 2 MB, e para depois de cerca de 2 segundos ou 20.000 arquivos (os números aparecem com `+`). Os limites são constantes em `internal/setupflow/project_metrics.go`.

### Cross-Auditing (Multi-LLM)

Utilize até 5 modelos diferentes nas etapas. É fortemente recomendado usar no mínimo 2 provedores distintos — ex.: Anthropic no MAKER e OpenAI/Gemini no GATEKEEPER — para evitar viés de confirmação na auditoria do código. Configure cada etapa via `MC_<AGENTE>_BIN` / `MC_<AGENTE>_MODEL` no `.makercycle/config/models.env` e guarde as chaves dos provedores correspondentes no `.makercycle/config/secrets.env` (ignorado pelo git, `0600`).

### Formas de Personalização

A precedência de configuração segue: **Flags CLI > Variáveis de Ambiente > `.makercycle/config/models.env` > Valores padrão em código**.

1. **Editar o arquivo `.makercycle/config/models.env`** (recomendado para configurações permanentes do projeto):
   ```env
   # Exemplo: ajustar modelos da Etapa 3 e Etapa 5
   MC_MAKER_MODEL="Gemini 3.8 Flash (High)"
   MC_GATEKEEPER_MODEL="Gemini 3.8 Flash (High)"
   ```

2. **Sobrescrever via variáveis de ambiente** (ideal para testes pontuais sem alterar arquivos):
   ```bash
   MC_MAKER_MODEL="GPT-OSS 120B (Medium)" makercycle -task "Adicionar paginação por cursor"
   ```

3. **Sobrescrever via flags do CLI**:
   ```bash
   makercycle -maker-model "Gemini 3.8 Flash (High)" -gatekeeper-model "Gemini 3.8 Flash (High)" -task "Adicionar paginação por cursor"
   ```

## Comparação de alternativas

Estas chaves configuram o [`-compare`](05-compare-alternatives.md). Defina em `.makercycle/config/models.env` ou exporte para uma execução.

O COMPARATOR deriva os pesos e julga as alternativas. Chaves vazias herdam o GATEKEEPER (sem a skill dele). Vale usar um provedor diferente do MAKER. Se `MC_COMPARATOR_BIN` apontar para outro CLI, o modelo e os argumentos do GATEKEEPER não são herdados.

| Chave | Para quê |
| :--- | :--- |
| `MC_COMPARATOR_BIN` | CLI do COMPARATOR |
| `MC_COMPARATOR_MODEL` | Nome do modelo passado ao CLI (`--model`) |
| `MC_COMPARATOR_ARGS` | Argumentos extras do CLI |
| `MC_COMPARATOR_SKILL` | Skill acrescentada ao prompt do COMPARATOR |

| Chave | Padrão | Para quê |
| :--- | :--- | :--- |
| `MC_COMPARE_MAX_ALTERNATIVES` | `4` | Máximo de alternativas |
| `MC_COMPARE_MIN_MARGIN` | `5` | Abaixo desta diferença, em pontos, é empate técnico |
| `MC_COMPARE_CRITERIA` | vazio | Pesos fixos, como `correcao=40,seguranca=30,custo=30` |
| `MC_COMPARE_FINAL` | `true` | `false` para no relatório |
| `MC_COMPARE_DETECT` | `true` | `false` desliga a detecção de alternativas |
| `MC_COMPARE_MAX_SIMULATIONS` | `5` | Máximo de simulações |
| `MC_COMPARE_SIM_TIMEOUT` | `10m` | Tempo limite de cada simulação e verificação final |
| `MC_COMPARE_ALLOW_COMBINATION` | `true` | `false` impede o veredito de combinação |

## Esforço do planejamento (MC_PLAN_EFFORT)

Por padrão, o PLANNER escreve o plano do mesmo jeito para qualquer projeto. O `MC_PLAN_EFFORT` permite pedir mais estrutura quando a mudança é maior.

| Nível | O que muda |
| :--- | :--- |
| `low` (padrão) | Nada. Mesmo fluxo e mesmos prompts de antes. |
| `medium` | O `PLAN.md` segue um roteiro fixo (Metadados, Motivo e Contexto, Requisitos e Cenários, Abordagem Técnica, Impacto de Regressão, Tasks) e cada Task lista em `Arquivos:` os arquivos que vai criar ou modificar. |
| `high` | Tudo do `medium`, mais um teto de arquivos por Task. O CRITIC reprova o plano que passar do teto. |

O `MC_PLAN_MAX_FILES` define esse teto. Ele só vale no `high`, o padrão é `5` e o valor precisa ser um inteiro maior que zero. Um valor inválido nele, ou um `MC_PLAN_EFFORT` desconhecido, interrompe a execução antes da Etapa 1.

No `medium` e no `high`, a lista `Arquivos:` passa a ser o escopo de escrita do MAKER. Ele pode ler qualquer arquivo do repositório, mas só pode criar ou modificar os arquivos listados na Task em andamento. O AUDITOR e o GATEKEEPER comparam o `git diff` com essas listas e apontam o que estiver fora delas.

Não há flag de CLI para isso. Defina em `.makercycle/config/models.env` ou sobrescreva em uma única execução com variável de ambiente, que sempre vence o arquivo:

```bash
MC_PLAN_EFFORT=high MC_PLAN_MAX_FILES=4 makercycle -task "Adicionar paginação por cursor"
```

### Revisão editorial (Humanizer)

A segunda linha do `PLAN.md` é `HUMANIZER: REQUIRED` quando a entrega tem texto voltado ao usuário final (copy de interface, mensagens, READMEs, documentação), ou `HUMANIZER: NONE` quando é só código. Apenas com `REQUIRED` o GATEKEEPER também revisa esse texto, buscando clareza, ritmo e naturalidade em PT-BR, sem alterar fatos, números, links, requisitos ou o comportamento do código. O resultado vai para o `DECISION.md`. Sugestão apenas de estilo nunca bloqueia o merge. Um plano de versão anterior, sem essa linha, é tratado como `NONE`.

As diretrizes vêm de `.makercycle/skills/humanizer/SKILL.md`, uma cópia fixa do [blader/humanizer](https://github.com/blader/humanizer) v4.0.0 (MIT). Se o arquivo não existir, o GATEKEEPER ainda faz a revisão, só que sem a referência a ele.

### Telemetria do plano

O `runs.csv` ganha quatro colunas no fim: `PlanEffort`, `PlanTasks`, `PlanTasksOverLimit` e `SpecRounds` (rodadas PLAN ↔ CHALLENGE). As onze primeiras colunas mantêm nome e posição, e um `runs.csv` antigo é atualizado automaticamente na próxima execução. O `TELEMETRY.md` ganha a seção `Telemetria do Plano` depois do histórico, listando só as execuções que registraram um nível de esforço. Execuções do `-setup` deixam essas colunas vazias.
