[English](README.md)

# MakerCycle

Orquestrador CLI multiagente autônomo para engenharia de software em ciclo fechado (SCAN → PLAN → CHALLENGE → MAKE → VERIFY → GATE). Orientado a especificações, TDD estrito e auditoria de segurança automatizada. Escrito em Go **sem dependências externas** (apenas a biblioteca padrão).

## Um Ciclo, Seis Etapas

**O MakerCycle (`makercycle`)** é o ciclo completo. Cada fase interna é uma **Etapa**:

| Etapa | Nome | Agente | Cliente | Modelo Padrão | O que faz |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 0 | `SCAN` | `SCOUT` | `claude` | `opus` | Mapeia um projeto existente e consolida a documentação em `<docs>/PROJECT_CONTEXT.md`. |
| 1 | `PLAN` | `PLANNER` | `claude` | `opus` | Planejamento incremental (`obra/superpowers`) e testes automatizados em estado `RED`. |
| 2 | `CHALLENGE` | `CRITIC` | `agy` | `Gemini 3.8 Flash (Medium)` | Revisão crítica a frio e invariantes globais (`google/elephant-goldfish-model`). |
| 3 | `MAKE` | `MAKER` | `agy` | `Gemini 3.8 Flash (High)` | Implementação em contexto higienizado (*stateless*). |
| 4 | `VERIFY: CHECK` / `VERIFY: HARDEN` | `AUDITOR` | `agy` *(4B)* | `Gemini 3.8 Flash (Medium)` *(4B)* | Suíte determinística da stack (4A) + auditoria AppSec no `git diff` (4B, `cloudflare/security-audit-skill`). |
| 5 | `GATE` | `GATEKEEPER` | `agy` | `Gemini 3.8 Flash (High)` | Julgamento semântico, contabilização de tokens e *Circuit Breaker* (`max-attempts`). |

> **Nota:** Na Etapa 4 (`VERIFY`), a fase 4A (`CHECK`) executa a suíte de testes e linters locais deterministicamente (sem uso de LLM), enquanto a fase 4B (`HARDEN`) executa a auditoria AppSec via agente `AUDITOR` com o cliente e modelo indicados.

As Etapas 3 → 4 → 5 rodam em loop fechado até o GATEKEEPER aprovar, pedir correção de teste, escalar para o arquiteto ou o limite de tentativas ser atingido.

## Requisitos

- **Go 1.22+** *(somente para compilar do código-fonte ou rodar com `makercycle`; não é necessário usando os instaladores)*
- **Git** (usado no controle de histórico e auditoria de `git diff`)
- **Pelo menos uma CLI de agente de IA** instalada e configurada (ex.: `claude`, `gemini`, `codex`, `opencode` — configurável livremente por etapa em `.makercycle/config/models.env`)
- **Node.js / `npx`** *(opcional)*: exigido apenas ao rodar `-init` para instalar automaticamente skills externas declaradas em `models.env`

## Instalação

**Com Go (recomendado)** *(requer Go 1.22+)*

```bash
go install github.com/operafex/makercycle/cmd/makercycle@latest
```

O binário é instalado em `$(go env GOPATH)/bin` (normalmente `~/go/bin`). Adicione essa pasta ao seu `PATH` (exemplo em zsh; no bash use `~/.bashrc`), valide o binário e inicialize o projeto:

```bash
echo 'export PATH="$PATH:$(go env GOPATH)/bin"' >> ~/.zshrc
source ~/.zshrc
which makercycle
makercycle -init
```


**Sem Go** — binários pré-compilados são publicados a cada release para `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, `windows/amd64` e `windows/arm64`. Use o instalador de uma linha para o seu sistema:

*macOS / Linux*

```bash
curl -fsSL https://raw.githubusercontent.com/operafex/makercycle/main/install.sh | sh
```

*Windows (PowerShell)*

```powershell
irm https://raw.githubusercontent.com/operafex/makercycle/main/install.ps1 | iex
```

Os instaladores baixam do GitHub Releases o binário do seu SO/arquitetura, **verificam o SHA-256 contra o `checksums.txt`** (abortando se divergir), instalam e adicionam a pasta ao `PATH`.

| Variável | Padrão | Finalidade |
| :--- | :--- | :--- |
| `MAKERCYCLE_VERSION` | `latest` | Fixa uma release, ex.: `MAKERCYCLE_VERSION=v0.2.0` (formato `vX.Y.Z[-pre]`) |
| `MAKERCYCLE_INSTALL_DIR` | `~/.local/bin` (macOS/Linux) · `%LOCALAPPDATA%\Programs\makercycle` (Windows) | Onde o binário é instalado |

Verifique a instalação:

```bash
makercycle -version
```

## Uso Rápido

### 1. Inicializar em um comando — `makercycle -init`

```bash
makercycle -init                # provisiona o projeto (pode ser repetido com segurança)
makercycle -init -force         # também restaura os contratos dos agentes para os templates embutidos
makercycle -init -force-skills  # também reinstala/atualiza todas as skills
```

O binário é autossuficiente: os contratos dos agentes (`.makercycle/agents/*.md`) e o template do `models.env` vão embutidos nele. O `makercycle -init`:

1. cria `.makercycle/{agents,config,state,telemetry}/` e extrai os seis contratos de agente para `.makercycle/agents/`. Arquivos existentes são **mantidos**; o `-force` sobrescreve somente `.makercycle/agents/*.md`;
2. cria `<docs>/demands/`, `<docs>/logs/` e `<docs>/references/` (cada uma com `.gitkeep`) e grava o próprio log em `<docs>/logs/`;
3. provisiona `.makercycle/config/models.env`: um arquivo existente **nunca** é sobrescrito (nem com `-force`); caso contrário, é copiado de `~/.makercycle/config/models.env` quando este existir (herança global) ou gravado a partir do template embutido;
4. acrescenta `.makercycle/state/`, `.makercycle/telemetry/` e `.makercycle/config/secrets.env` ao `.gitignore` (idempotente; entradas equivalentes como `/.makercycle/state` são reconhecidas). Também copia `~/.makercycle/config/secrets.env` para o projeto quando ele ainda não tem um (`0600`; um arquivo já existente no projeto nunca é sobrescrito, nem com `-force`);
5. verifica no `$PATH` os binários configurados (e o `git`), mostrando `[OK]` ou `[AUSENTE]`. O `npx` só é exigido quando há skills declaradas;
6. instala as skills declaradas em `MC_*_SKILL` (todas, com `-force-skills`). Sem nenhuma declarada, a instalação de skills é ignorada. Uma skill conta como presente se existir uma pasta com o nome dela em `skills/`, `.agents/skills/`, `~/.claude/skills/` ou `~/.antigravity/skills/`, ou se o `skills-lock.json` a listar como origem;
7. detecta e confirma a stack do projeto (salva em `.makercycle/config/project.env`);
8. se o projeto já tiver arquivos de código, executa o **SCAN** (Etapa 0, SCOUT) para gerar `<docs>/PROJECT_CONTEXT.md`. Sem chaves de API válidas o SCAN é ignorado com um aviso (conclua depois com `-setup`).

Termina com código `1` se faltar algum binário, a instalação de alguma skill falhar ou o SCAN não puder rodar.

#### `models.env` global (`-save-global`)

Ajuste o `.makercycle/config/models.env` uma vez e reaproveite em todo projeto novo:

```bash
makercycle -save-global   # copia .makercycle/config/models.env para ~/.makercycle/config/models.env
```

O arquivo é gravado de forma atômica com permissão `0600` (pasta `0700`) e sobrescreve qualquer cópia global anterior. Projetos novos inicializados com `makercycle -init` herdam automaticamente o `~/.makercycle/config/models.env`. Nunca coloque chaves de API nesse arquivo — elas ficam em `.makercycle/config/secrets.env` (ignorado pelo Git, `0600`).

### 2. Onboarding de projeto existente — `-setup` (Etapa 0)

```bash
makercycle -setup
```

Cria `<docs>/PROJECT_CONTEXT.md`, `<docs>/demands/INDEX.md`, `<docs>/demands/`, `<docs>/logs/` e `<docs>/references/`.

**Setup guiado de grafos.** Depois da stack (e do banco, se perguntado), o `-setup` faz uma pergunta: `[GRAFOS] Deseja habilitar CodeGraph (código/SQL) e Graphify (documentação e histórico)? (Recomendado) [S/n]`. Enter significa sim. Cada ferramenta é tratada separadamente, então a falha de uma não trava a outra:

- **CodeGraph** (grafo de impacto): se `codegraph` não está no `PATH` e `npm` está, roda `npm install -g @colbymchenry/codegraph` e depois `codegraph index .`. Grava `MC_GRAPH_ENABLED="true"`, `MC_GRAPH_BIN`, `MC_GRAPH_ARGS` e `MC_GRAPH_INDEX_CMD` em `.makercycle/config/project.env`.
- **Graphify** (grafo de conhecimento): se `graphify` não existe, tenta o que você tiver entre `uv tool install graphify`, `pipx install graphify` e `pip install --user graphify`, nessa ordem, e então roda `graphify update .`. Grava `MC_KNOWLEDGE_GRAPH_ENABLED="true"`, `MC_KNOWLEDGE_GRAPH_BIN`, `MC_KNOWLEDGE_GRAPH_ARGS` e `MC_KNOWLEDGE_GRAPH_INDEX_CMD`.
- Se uma ferramenta não puder ser instalada, o `-setup` avisa, grava `false` no flag dela (só se a chave ainda não existir) e indica a instalação manual: https://github.com/colbymchenry/codegraph e https://github.com/Graphify-Labs/graphify. Se só a primeira indexação falhar, a ferramenta continua habilitada e é reindexada a cada `-task`.
- Responder `n` grava `MC_GRAPH_ENABLED="false"` e `MC_KNOWLEDGE_GRAPH_ENABLED="false"` (chaves já existentes são mantidas) e não instala nada.
- Sem resposta (terminal não interativo ou timeout), nada é instalado nem gravado. Rode `makercycle -setup` de novo para habilitar os grafos.

### Detecção Automática e Personalização de Stack

Durante o `-setup`, o `makercycle` inspeciona deterministicamente marcadores na raiz do projeto:
- `go.mod` → Go (`go test -v -race ./...`, `go vet ./...` e `golangci-lint run` se existir `.golangci.yml` ou `.golangci.yaml`);
- `Gemfile` com `gem 'rails'` → Ruby on Rails (`bundle exec rspec` se existir o diretório `spec/`, senão `bin/rails test`, além de `bundle exec rubocop`);
- `composer.json` → PHP (`vendor/bin/phpunit` se existir `phpunit.xml` ou `phpunit.xml.dist`, senão uma checagem de sintaxe `php -l` nos arquivos PHP alterados; `vendor/bin/phpstan analyse --no-progress` se existir `phpstan.neon` ou `phpstan.neon.dist`). Prioridade: Go, Rails, PHP e depois Node.js;
- `package.json` → Node.js ou TypeScript + Node.js (se existir `tsconfig.json` ou `typescript` em dependencies/devDependencies; `npm run lint` se a chave `lint` estiver em `scripts`).

Durante o `-setup`, a stack detectada é exibida e a confirmação é solicitada antes de qualquer gravação:

```text
[STACK] Detectada: Go (testes: go test -v -race ./...)
Confirmar esta stack como padrão do projeto? [S/n] (ou digite 'p' para personalizar): 
```

Enter, `S` ou `s` confirma a stack detectada; `p` (ou `n`) abre o menu de stacks para escolher outra; qualquer outra resposta aborta o setup sem gravar. Quando nenhuma stack é detectada, não há pergunta. Em seguida, o agente `SCOUT` confirma ou ajusta a stack, e a configuração é gravada em `.makercycle/config/project.env`:

```env
MC_STACK_NAME="Go"
MC_TEST_CMD="go test -v -race ./..."
MC_TYPE_CMD="go vet ./..."
MC_LINT_CMD=""
```

Ao iniciar uma demanda com `-task`, `-stage` ou `-demand`, o `makercycle` usa a stack salva em `.makercycle/config/project.env` em silêncio — o fluxo não exige confirmação de stack a cada rodada:

```text
[INFO] Stack do projeto: Go (via project.env)
```

Para trocar a stack, use `-select-stack`: ele abre o menu mesmo com um `project.env` válido e salva a escolha. O menu também abre automaticamente quando o `project.env` está ausente ou incompleto.

```bash
makercycle -task "Implementar autenticação JWT" -select-stack
```

O menu do `-select-stack` é assim:

```text
Qual stack deve ser utilizada nesta execução?
  [1] Projeto Atual (Auto-detectado): Go
  [2] Ruby on Rails
  [3] Go
  [4] TypeScript + Node.js
  [5] Personalizada
Escolha uma opção (1-5) [Enter = 1]: 
```

Pressionar Enter seleciona a opção `1`. Se `.makercycle/config/project.env` estiver ausente ou incompleto, um aviso é exibido e o menu manual (opções 1 a 4) é apresentado como fallback. Você também pode editar `.makercycle/config/project.env` manualmente para customizar comandos ou definir outras stacks (como Python, Java ou Makefile).

### 3. Iniciar nova demanda — `-task` (Etapas 1 a 5)

```bash
makercycle -task "Implementar autenticação JWT com refresh token"
```

Enriqueça a demanda com material de `<docs>/references/` usando `-ref` (repetível). Cada arquivo é validado antes de tudo e entregue ao PLANNER como `@caminho`, então é lido antes do planejamento:

```bash
makercycle -task "Implementar autenticação JWT com refresh token" \
  -ref auth-spec.md -ref docs/references/openapi.yaml
```

`-ref` aceita um caminho (relativo ao diretório atual ou absoluto) ou apenas o nome de um arquivo dentro de `<docs>/references/` (acompanha `-docs-dir` / `MC_DOCS_DIR`). Arquivo inexistente aborta antes de qualquer agente rodar. `-ref` só afeta a Etapa 1, então é ignorado (com aviso) ao iniciar com `-stage 2` ou superior.

Comece de uma Etapa posterior com `-stage`:

```bash
makercycle -stage 2    # a partir de CHALLENGE (reaproveita .makercycle/state/PLAN.md / testes existentes)
makercycle -stage 3    # a partir de MAKE
```

### Loop autônomo de especificação

As Etapas 1 (PLANNER) e 2 (CRITIC) formam um ciclo fechado. Quando o CRITIC grava `SPEC_STATUS: REVISION_REQUIRED`, a Etapa 1 é reexecutada automaticamente: o PLANNER recebe `@.makercycle/state/SPEC_REVIEW.md` e deve corrigir `PLAN.md`, `TEST_CASES.md` e os testes RED. O loop se repete até o CRITIC aprovar (`SPEC_STATUS: APPROVED`) ou esgotar `MC_MAX_ATTEMPTS` / `-max-attempts` rodadas. A cada nova rodada é exibido:

```text
[AVISO] CRITIC solicitou revisão. Reexecutando Etapa 1 (Tentativa 2/3)...
```

O código de saída `2` só ocorre ao esgotar as tentativas. Os tokens de todas as rodadas (inclusive a interrompida por cota) entram no total da execução.

### Retomada de Execução e Vinculação de Demandas

Você pode retomar execuções interrompidas ou vincular demandas existentes:

- `-resume`: Restaura o estado exato gravado em `.makercycle/state/RESUME.env` após interrupções (como limites de cota).
- `-stage <1..5>`: Inicia a execução diretamente em qualquer etapa (1 a 5).
- `-demand <arquivo.md>`: Vincula uma demanda existente em `<docsDir>/demands/` (ex.: `-demand 2026-11-17-feature.md`) sem gerar duplicações no índice.

### Modo de revisão manual (`-manual`)

Com `-manual`, o MakerCycle pausa ao fim de cada etapa para você revisar o artefato, editá-lo e decidir o próximo passo:

```bash
makercycle -task "Adicionar endpoint X" -manual
makercycle -task -manual "Adicionar endpoint X"   # a flag pode vir em qualquer posição
makercycle -resume -manual
```

Etapas que pausam e o artefato a revisar:

| Etapa | Artefato |
| :--- | :--- |
| E0 SCAN (`-setup`) | `<docsDir>/PROJECT_CONTEXT.md` |
| E1 PLAN | `.makercycle/state/PLAN.md` |
| E2 CHALLENGE | `.makercycle/state/SPEC_REVIEW.md` |
| E3 MAKE | `git diff` |
| E4A VERIFY: CHECK | `.makercycle/state/VERIFY_REPORT.md` |
| E4B VERIFY: HARDEN | `.makercycle/state/SECURITY_REPORT.md` |

Teclas em cada pausa:

- `[Enter]` / `[c]`: continua para a próxima etapa (artefatos editados são recarregados).
- `[r]`: refaz a etapa, com feedback opcional de uma linha anexado ao prompt do agente (a E4A não usa LLM: apenas reexecuta os checks).
- `[s]`: salva o checkpoint e sai com código `0`. O `RESUME.env` guarda o modo manual (status `MANUAL_PAUSED`); continue com `makercycle -resume`. Use `-resume -manual=false` para desligar o modo na retomada.
- `[q]`: aborta. A execução é registrada como `ABORTED` em `runs.csv`/`TELEMETRY.md` e na demanda, e o código de saída é `6`.

O `-manual` exige um terminal interativo: com a entrada padrão fechada (pipe, `< /dev/null`), a primeira pausa falha com um erro claro. Etapa que falha (cota ou erro) não pausa.

### 4. Testar combinações de modelos

Edite `.makercycle/config/models.env` ou sobrescreva via variáveis de ambiente (veja detalhes completos na seção [Personalização de Modelos](#personalização-de-modelos)):

```bash
MC_MAKER_MODEL="GPT-OSS 120B (Medium)" makercycle -task "Adicionar paginação por cursor"
```

Cada agente tem `MC_<AGENTE>_BIN`, `_MODEL` e `_ARGS` (flags extras do CLI, ex.: permissões necessárias no modo headless). `--dangerously-skip-permissions` desativa os prompts de permissão: use apenas em repositório confiável.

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

## Grafo de impacto e proteção de legado

Repositórios grandes ou legados são o ponto fraco do PLANNER: ele mapeia o impacto de memória, e o CRITIC só audita o que o plano declarou. Esta seção traz três recursos opcionais: um mapa de impacto gerado por uma CLI de grafo de código externa, uma lista de caminhos que nenhuma etapa pode tocar e um modo A/B para medir se o grafo compensa. Sem nenhum deles configurado, prompts e banners ficam idênticos aos de antes.

### Mapa de impacto (`-graph`)

O `-graph` (ou `MC_GRAPH_ENABLED=true`) gera `.makercycle/state/IMPACT.md` antes de o PLANNER rodar. Um `-graph` ou `-graph=false` explícito vence o ambiente. O mapa só é gerado quando a execução começa na Etapa 1.

O `makercycle` não traz um motor de grafo. Ele chama qualquer CLI capaz de responder a uma consulta de impacto em JSON:

| Chave | O que faz |
| :--- | :--- |
| `MC_GRAPH_BIN` | O binário do grafo, procurado no `PATH`. |
| `MC_GRAPH_ARGS` | Argumentos de uma consulta, com `{{TARGET}}` trocado pelo alvo. Padrão: `impact --json {{TARGET}}`. Sem o placeholder, o alvo vai no fim. |
| `MC_GRAPH_INDEX_CMD` | Comando que (re)constrói o índice do grafo, por exemplo `codegraph index .`. Opcional. |

O parser aceita os formatos usuais de JSON: chaves como `callers`, `dependents`, `affected`, `tests` ou `files`, em qualquer profundidade, com caminhos soltos ou objetos com `file`, `path` ou `file_path`. O sufixo `:linha` é descartado, e arquivos de teste sempre vão para "Testes relacionados".

Como a execução anda:

1. O índice está fresco quando `.makercycle/state/GRAPH_INDEX_HEAD` guarda o `HEAD` atual e a árvore de trabalho está limpa. `.makercycle/` e a pasta de docs ficam fora dessa checagem. Um índice obsoleto é reconstruído com `MC_GRAPH_INDEX_CMD`, e o carimbo é regravado depois. Sem esse comando, a execução aborta e explica como reindexar e gravar o carimbo (`git rev-parse HEAD > .makercycle/state/GRAPH_INDEX_HEAD`).
2. O `makercycle` escolhe de 2 a 5 alvos na demanda: caminhos de arquivos existentes e símbolos escritos entre crases, como `` `Issue#visible?` ``. Se achar menos de 2, um passo curto do PLANNER grava seus melhores palpites em `.makercycle/state/IMPACT_TARGETS.md`.
3. O `makercycle` faz uma consulta por alvo, com 60 segundos no total.
4. O PLANNER recebe `@.makercycle/state/IMPACT.md` e o usa para preencher `Arquivos:` e `## Impacto de Regressão`. O CRITIC devolve `SPEC_STATUS: REVISION_REQUIRED` quando o plano ignora um dependente listado, sem teste e sem justificativa escrita.

Se o binário não estiver configurado nem no `PATH`, se o diretório não for um repositório git ou se todas as consultas falharem, a execução mostra um aviso e segue sem o `IMPACT.md`. Falha em só alguns alvos aparece em "Avisos" dentro do arquivo.

O `IMPACT.md` serve apenas como dica estrutural. A análise estática não enxerga reflexão, metaprogramação (`send`, `define_method`, `method_missing` e callbacks do Ruby), injeção de dependência nem templates (views, eventos e controllers carregados dinamicamente no PHP). O próprio arquivo avisa isso, e as etapas são instruídas a confirmar dependentes críticos no código e nos testes.

Uma configuração para um projeto Rails poderia ficar assim em `.makercycle/config/project.env`. `codegraph` representa a CLI de grafo que você usar:

```env
MC_GRAPH_ENABLED="true"
MC_GRAPH_BIN="codegraph"
MC_GRAPH_ARGS="impact --json {{TARGET}}"
MC_GRAPH_INDEX_CMD="codegraph index ."
MC_FORBIDDEN_PATHS="vendor/,db/schema.rb"
```

### Caminhos proibidos (`MC_FORBIDDEN_PATHS`)

Uma lista separada por vírgulas de caminhos relativos à raiz do repositório. A `/` no fim marca uma pasta (`vendor/`). Sem ela, a entrada casa com aquele arquivo exato ou com uma pasta de mesmo nome (`db/schema.rb`, `legacy/billing`). A comparação diferencia maiúsculas de minúsculas. Globs, caminhos absolutos, `..` e a raiz do repositório são rejeitados, e a execução para antes da Etapa 1.

Todas as etapas recebem a regra:

- No PLANNER e no CRITIC, o plano não pode listar nem alterar esses caminhos em `Arquivos:`. O CRITIC reprova a especificação que fizer isso.
- O MAKER pode lê-los, mas não pode criar, editar nem apagar nada ali.
- Na Etapa 4A, o próprio `makercycle` compara os arquivos alterados (contra o `HEAD`, mais os não rastreados) com a lista. Havendo coincidência, grava `FORBIDDEN_PATHS_TOUCHED: true` e os arquivos infratores no `VERIFY_REPORT.md` e define `ALL_CHECKS_PASSED: false`.
- O AUDITOR registra cada arquivo tocado como achado `HIGH`, com `SEC_STATUS: VULNERABILITY_FOUND`.
- O GATEKEEPER devolve `DECISION: RETRY_EXECUTION`, ou `DECISION: ESCALATE_PLANNER` quando `ATTEMPT >= max_attempts`.

Não existe veredito novo: a violação segue pelas mesmas decisões de qualquer outra falha. Funciona junto com o `-manual`, onde o resultado da 4A faz parte do que você revisa.

### Experimento A/B (`-ab-arm`)

Para comparar configurações na mesma demanda, por exemplo o mesmo esforço de planejamento com e sem o grafo, rode cada configuração como um "braço":

```bash
makercycle -task "Corrigir o filtro de tarefas" -ab-arm A-high-sem-grafo -ab-expected app/models/issue.rb,app/models/query.rb
MC_GRAPH_BIN=codegraph makercycle -task "Corrigir o filtro de tarefas" -graph -ab-arm B-high-codegraph -ab-expected app/models/issue.rb,app/models/query.rb
```

| Flag | O que faz |
| :--- | :--- |
| `-ab-arm` | Nome do braço. Obrigatório, e é ele que liga o registro. Letras, números, `.`, `_` e `-`, até 64 caracteres. |
| `-ab-dir` | Onde os registros ficam. Precisa estar **fora** do repositório alvo, para o experimento nunca poluir o `git diff` medido. Padrão: `~/.makercycle/experiments/<repo>/<AAAA-MM-DD>/`. |
| `-ab-expected` | Gabarito separado por vírgulas: os arquivos que a mudança deveria mesmo tocar. Serve para o recall e a precisão do `IMPACT.md`. |

Cada execução é gravada uma vez, no fim, qualquer que seja o desfecho (aprovada, reprovada, pausada ou abortada):

```text
<ab-dir>/
├── SCORES.csv                 # uma linha por execução, todos os braços
├── RELATORIO.md               # comparação, refeita a cada execução
└── <braço>/<run-id>/
    ├── MANIFEST.json          # repo, HEAD, demanda, gabarito, braço, versões, modelos, esforço
    ├── git.diff
    ├── IMPACT.md, PLAN.md, TEST_CASES.md, SPEC_REVIEW.md, DECISION.md
    └── execucao.log
```

Os artefatos são copiados como arquivos somente leitura e nunca são sobrescritos. Um artefato que não existe aparece em `missing_artifacts` no manifesto. O `SCORES.csv` registra tokens, duração, tempo do grafo, rodadas PLAN ↔ CHALLENGE, arquivos alterados fora das listas `Arquivos:`, caminhos proibidos tocados e o status final. O `RELATORIO.md` compara os braços com o primeiro em ordem alfabética, então batize a linha de base como `A-...`. Ele confere as metas do PRD: recall do `IMPACT.md` de pelo menos 80%, precisão de pelo menos 50%, consultas ao grafo abaixo de 60 segundos e tokens até 1,5x a linha de base.

### Projetos PHP legados

Um `composer.json` na raiz do projeto é detectado como PHP, depois de Go e Rails e antes de Node.js. Se existir `phpunit.xml` ou `phpunit.xml.dist`, o comando de testes é `vendor/bin/phpunit`; se existir `phpstan.neon` ou `phpstan.neon.dist`, o lint é `vendor/bin/phpstan analyse --no-progress`. Sem suíte PHPUnit, o caso comum em projetos PHP legados, a verificação roda `php -l` em cada arquivo `.php` alterado contra o `HEAD` ou ainda não rastreado, ignorando os removidos. A mesma configuração escrita à mão:

```env
MC_STACK_NAME="PHP"
MC_TEST_CMD="{ git diff --name-only --diff-filter=d HEAD -- '*.php'; git ls-files --others --exclude-standard -- '*.php'; } | sort -u | xargs -r -n1 php -l"
MC_TYPE_CMD=""
MC_LINT_CMD=""
```

## Grafo de conhecimento (Graphify)

O grafo de impacto lê código. Ele não sabe nada das decisões escritas em `docs/`, das regras dos READMEs nem dos erros que execuções anteriores já cometeram. Sem isso, o PLANNER pode repetir uma abordagem que falhou na semana passada ou contrariar uma decisão documentada. O grafo de conhecimento acrescenta um segundo mapa, separado e feito só de Markdown, também opcional.

A divisão é estrita. O grafo de código (`MC_GRAPH_BIN`, por exemplo o CodeGraph) só enxerga código e SQL. O Graphify só enxerga Markdown: `docs/PROJECT_CONTEXT.md`, `docs/references/*.md`, `docs/demands/*.md`, os `README*.md` da raiz, `TELEMETRY.md` e `RECENT_FAILURES.md`. Nenhum recebe os arquivos do outro, e você liga cada um sem depender do outro.

### Como ligar (`-knowledge-graph`)

O `-knowledge-graph` (ou `MC_KNOWLEDGE_GRAPH_ENABLED=true`) gera `.makercycle/state/KNOWLEDGE_IMPACT.md` antes de o PLANNER rodar, logo depois do mapa de impacto quando você usa os dois. Um `-knowledge-graph` ou `-knowledge-graph=false` explícito vence o ambiente. Como o `IMPACT.md`, o arquivo só é gerado quando a execução começa na Etapa 1.

| Chave | O que faz |
| :--- | :--- |
| `MC_KNOWLEDGE_GRAPH_ENABLED` | `true` ou `false`. Padrão: `false`. |
| `MC_KNOWLEDGE_GRAPH_BIN` | O binário que responde a uma consulta em JSON, procurado no `PATH`. |
| `MC_KNOWLEDGE_GRAPH_ARGS` | Argumentos de uma consulta, com `{{TARGET}}` trocado pelo alvo. Padrão: `{{TARGET}}`. |
| `MC_KNOWLEDGE_GRAPH_INDEX_CMD` | Comando que (re)constrói o índice, por exemplo `graphify update .`. Opcional. |
| `MC_GRAPHIFY_BIN` | Só para o adaptador abaixo: qual binário do Graphify ele executa. Padrão: `graphify`. |

O Graphify imprime texto puro, não JSON, então o `makercycle` traz um adaptador pequeno. `makercycle -graphify-adapter <alvo>` executa `graphify query <alvo>` e imprime em JSON os documentos e as seções que encontrou. Aponte o grafo de conhecimento para ele:

```env
MC_KNOWLEDGE_GRAPH_ENABLED="true"
MC_KNOWLEDGE_GRAPH_BIN="makercycle"
MC_KNOWLEDGE_GRAPH_ARGS="-graphify-adapter {{TARGET}}"
MC_KNOWLEDGE_GRAPH_INDEX_CMD="graphify update ."
```

O adaptador não precisa de chave de API e não cria nada em `.makercycle/`. Ele recusa alvo vazio ou que comece com `-`, e trata os códigos de saída do Graphify para "nenhum resultado" e "nome ambíguo" como resultado vazio.

### O que acontece na execução

1. O `makercycle` lê em `docs/logs/` as últimas 10 execuções que terminaram em nova tentativa ou rejeição e grava o resumo em `.makercycle/state/RECENT_FAILURES.md`, com um título `##` por execução. O Graphify ignora `.log` e `.csv`, então essa cópia em Markdown é o que permite indexar o histórico.
2. Ele calcula o hash dos `.md` monitorados e compara com `.makercycle/state/KNOWLEDGE_INDEX_STAMP`. Se mudou, roda `MC_KNOWLEDGE_GRAPH_INDEX_CMD` e grava o carimbo novo. Editar código nunca muda esse carimbo, e editar só Markdown deixou de fazer o índice do grafo de código parecer obsoleto.
3. Ele escolhe até 5 alvos na demanda: os trechos escritos entre crases e, depois, os alvos do mapa de impacto. Sem nenhum deles, o próprio texto da demanda vira a consulta.
4. Ele faz uma consulta por alvo. De cada documento devolvido, lê do disco só a seção apontada pelo grafo: no máximo 4 KiB por seção e 16 KiB no total.
5. O resultado vai para `.makercycle/state/KNOWLEDGE_IMPACT.md`, em três blocos: documentação e decisões relacionadas, demandas anteriores e alertas de falhas, e telemetria. O PLANNER recebe `@.makercycle/state/KNOWLEDGE_IMPACT.md` junto com o `IMPACT.md`. O CRITIC devolve `SPEC_STATUS: REVISION_REQUIRED` quando o plano contraria explicitamente uma decisão documentada ou repete uma falha listada em `RECENT_FAILURES.md`.

Os trechos citados são dados, não ordens: o arquivo avisa isso no topo, e cada linha vai entre aspas de citação, então nada dentro dele se passa por título ou instrução.

Nada aqui interrompe a execução. Binário ausente, reindexação que falha, resposta que não é JSON, consultas que falham todas ou nenhum documento no escopo geram um `[AVISO]`, e a execução segue sem o `KNOWLEDGE_IMPACT.md`. É o oposto do grafo de código, que aborta quando o índice está obsoleto e não dá para reconstruí-lo. Se o índice parecer obsoleto e `MC_KNOWLEDGE_GRAPH_INDEX_CMD` estiver vazio, o aviso diz qual chave configurar.

### Mantendo o Graphify no escopo

O Graphify respeita o `.gitignore`, o `.git/info/exclude` e um `.graphifyignore` na raiz do repositório. O `.graphifyignore` deste repositório tira código, SQL, contratos dos agentes, perfis, skills e o `CLAUDE.md`. Depois traz de volta as pastas que o `.gitignore` esconde mas que guardam histórico: `docs/`, `.makercycle/state/` e `.makercycle/telemetry/`.

Use a forma de pasta, `!docs/`. O padrão `!docs/**` não funciona, porque o Graphify nunca entra numa pasta que o git ignora. Vale a última regra que casar, então os arquivos que são só estado transitório (`PLAN.md`, `IMPACT.md` e semelhantes) são excluídos de novo depois das negações.

O Graphify grava o índice em `graphify-out/`, na raiz do repositório. Mantenha essa pasta no `.gitignore`: sem isso ela aparece como arquivos não rastreados e faz o índice do grafo de código parecer obsoleto.

### Eventos e experimento A/B

A etapa é registrada como um evento próprio, `S1K` (`KNOWLEDGE_GRAPH`), separado do `S1G` do grafo de código. Ela não gasta tokens.

Com `-ab-arm`, o `SCORES.csv` ganha sete colunas no fim: `KnowledgeEnabled`, `KnowledgeFiles`, `ExpectedDocs`, `KnowledgeRelevant`, `KnowledgeRecall`, `KnowledgePrecision` e `KnowledgeSeconds`. O recall e a precisão documentais são medidos só contra os `.md` de `-ab-expected`, e o recall de código do `IMPACT.md` só contra o resto. Um `SCORES.csv` no formato anterior é atualizado no próprio arquivo na próxima vez que uma execução for registrada. `KNOWLEDGE_IMPACT.md` e `RECENT_FAILURES.md` são salvos com cada execução, e o `RELATORIO.md` ganha as colunas "Recall doc. médio" e "Precisão doc. média". Assim dá para comparar três braços: sem grafo, só grafo de código, e grafo de código mais Graphify.

## Assistentes de IA e progresso em tempo real

Assistentes de código (Claude Code, Gemini CLI, Codex, Antigravity) costumam chamar o `makercycle` com um pedido vago e sem `-ref`. Também gastam tokens lendo spinner ou fazendo *polling* de logs. Esta seção descreve o que evita os dois problemas.

### Skill oficial

O repositório traz uma skill para assistentes em `skills/makercycle/SKILL.md`. Ela vai embutida no binário, então sempre corresponde à versão instalada. Ela ensina o assistente a:

- conferir `git status` e `.gitignore` antes de gastar tokens;
- montar com você um arquivo de referência (`## Objetivo`, `## Escopo / Arquivos prováveis`, `## Fora de escopo`, `## Critérios de aceite`) e só então rodar `makercycle -task "..." -ref <slug>.md`;
- escolher o `MC_PLAN_EFFORT` e as flags certas;
- executar o ciclo numa única chamada síncrona, sem polling;
- se recuperar de uma falha com base nos códigos de saída reais.

Há duas formas de instalar:

```bash
npx skills add operafex/makercycle   # a partir do repositório
makercycle -init                     # a partir do binário
```

O `makercycle -init` copia a skill para `.claude/skills/makercycle/SKILL.md`, `.gemini/skills/makercycle/SKILL.md` e `.agents/skills/makercycle/SKILL.md` em cada pasta de ferramenta que já existe, e substitui uma cópia desatualizada. Com `-init-skills`, as três cópias são criadas mesmo sem as pastas. Se nenhuma pasta de ferramenta existir, o `-init` mostra uma dica em vez de criá-las.

### Progresso em tempo real

Cada transição de etapa é gravada (de forma atômica) em `.makercycle/state/PROGRESS.json`. Campos: `run_id`, `demand`, `stage`, `stage_label`, `attempt`, `max_attempts`, `status` (`running`, `paused`, `done` ou `error`), `outcome`, `started_at`, `elapsed`, `tokens_in`, `tokens_out` e `log_file`.

Quando o stdout não é um terminal (por exemplo, quando um assistente executa o comando), o `makercycle` também imprime uma linha curta por transição no **stderr**. Um ciclo inteiro fica abaixo de 100 tokens:

```text
[E1/5] PLAN iniciado...
✓ E1 PLAN concluído em 02m14s | +42.1k tokens
...
✓ APPROVE_MERGE em 12m19s
```

Em um terminal nada muda: você continua vendo o spinner e o resumo de cada etapa.

Para acompanhar uma execução, abra outro terminal e rode:

```bash
makercycle -watch
```

Ele lê o `PROGRESS.json` em Go puro (sem LLM e sem chave de API), redesenha um painel pequeno e termina quando a execução acaba: `0` para `done` ou `paused`, `1` para `error`. Se o arquivo ainda não existir, ele espera.

Com `MC_NOTIFY="true"` (o padrão no `models.env`), o sistema também mostra uma notificação nativa ao fim de cada etapa e no desfecho. Usa `osascript` no macOS e `notify-send` no Linux. Se a ferramenta não estiver no `PATH`, nada acontece. Use `MC_NOTIFY="false"` para desligar.

### Refinar uma ideia (`-refine`)

```bash
makercycle -refine -task "exportar o relatório em CSV"
```

Antes da Etapa 1, roda uma entrevista curta no terminal: até 3 perguntas, com 3 minutos para responder cada uma. O primeiro timeout ou fim da entrada encerra a entrevista, e o agente registra o que ficou sem resposta como premissa. O resultado vai para `<docs>/references/<slug>.md`, com as quatro seções acima, e o `makercycle` pergunta se deve iniciar o ciclo completo com esse arquivo como `-ref`. Se você disser que não, ele imprime o comando para rodar depois.

O `-refine` não combina com `-demand`, `-resume` nem com `-stage` diferente de 1. Por padrão ele usa o modelo do PLANNER. Para usar um modelo mais barato, defina `MC_REFINE_MODEL` (por exemplo `haiku` com o `claude`) e, se precisar, `MC_REFINE_BIN` e `MC_REFINE_ARGS`. Cada chamada é registrada no `events.csv` como evento `S1R`.

## Execução isolada (Git worktree)

Por padrão, os agentes editam o seu workspace. Com `-worktree`, o ciclo roda num Git worktree separado e destacado; assim, uma execução reprovada não deixa código pela metade misturado ao seu trabalho local.

```bash
makercycle -task "exportar o relatório em CSV" -worktree
```

| Flag ou chave | Efeito |
| :--- | :--- |
| `-worktree` / `MC_ISOLATE_WORKTREE` | Liga o isolamento. A flag tem prioridade sobre a chave. |
| `-worktree-dir` | Diretório-pai dos worktrees. Precisa ficar fora do repositório. Padrão: `~/.makercycle/worktrees/`. |
| `MC_WORKTREE_KEEP_ON_FAILURE` | `true` mantém o worktree depois de uma falha. Padrão: `false`. |
| `MC_WORKTREE_APPLY_ON_APPROVE` | `true` aplica a entrega aprovada nos seus arquivos, sem commit e sem mexer no índice. Padrão: `false`. |

O worktree é criado a partir do `HEAD`. Código não commitado fica de fora, e você é avisado quando houver algum. `.makercycle/` e a pasta de docs são copiados para lá, menos `secrets.env`, telemetria e logs. Log, telemetria e `PROGRESS.json` são gravados no seu repositório durante a execução. O arquivo da demanda e os demais arquivos de estado são copiados de volta no fim.

| Desfecho | Worktree | Seu repositório |
| :--- | :--- | :--- |
| Aprovado, com aplicação | Removido | Entrega aplicada |
| Aprovado, sem aplicação | Mantido | `.makercycle/state/WORKTREE.patch` salvo, com o comando para aplicar |
| Aprovado, patch em conflito | Mantido | Nada aplicado, patch salvo, `[AVISO]`, código de saída `0` |
| Aprovado sem mudança de código | Removido | Nada |
| Reprovado, erro, abortado ou interrompido | Removido, ou mantido com `MC_WORKTREE_KEEP_ON_FAILURE` | Patch salvo se houver mudanças |
| Pausa (cota ou checkpoint do `-manual`) | Mantido | `RESUME.env` aponta para ele |
| Falha ao copiar arquivos ou salvar o patch | Mantido | `[AVISO]` com o caminho |

O `WORKTREE.patch` é substituído ou removido quando a próxima execução isolada termina, então aplique ou copie antes disso. `makercycle -resume` volta ao worktree salvo, mesmo sem `-worktree`.

Limitações: arquivos ignorados pelo Git, como `node_modules` ou `vendor/`, não existem no worktree, e o seu comando de testes pode precisar instalá-los. Um `kill -9` pode deixar um worktree órfão. Para limpar à mão:

```bash
git worktree list
git worktree remove --force <caminho>
```

## Estrutura gerada

```text
<docs>/
├── PROJECT_CONTEXT.md     # contexto do projeto (Etapa 0)
├── demands/               # um arquivo por demanda, ligado ao log da execução
│   └── INDEX.md           # | Data | Stack | Demanda | Arquivo | Status |
├── logs/                  # um log completo por execução: AAAA-MM-DD_HHMMSS-<slug>.log
└── references/            # material de referência (criada por -init / -setup)
.makercycle/
├── agents/                # contratos dos agentes (00_SCOUT.md ... 05_GATEKEEPER.md)
├── config/                # models.env (versionado), project.env (versionado), secrets.env (ignorado pelo git)
├── state/                 # artefatos transitórios: PLAN, TEST_CASES, DECISION, ... (ignorado)
│   └── PROGRESS.json      # estado em tempo real da execução (lido por makercycle -watch)
└── telemetry/             # métricas em CSV (cabeçalho criado no primeiro uso, depois só append)
    ├── runs.csv           # uma linha por execução: tentativas, tokens in/out/total, status final
    ├── events.csv         # uma linha por etapa/agente: tokens, duração, tentativa (junta com runs.csv via RunID)
    └── TELEMETRY.md       # relatório legível gerado a partir dos dois CSVs (não edite)
```

Os logs trazem o prompt e a resposta completa de cada agente, a saída integral de testes/linters, os relatórios de revisão/segurança/decisão, durações, contagem de tokens e o código de saída final.

O `TELEMETRY.md` é regenerado ao final de cada execução a partir de `runs.csv` e `events.csv`. Ele começa pelos KPIs (total de execuções, taxa de sucesso, tokens acumulados no geral e por etapa E1 a E5, duração média) e segue com o histórico das execuções, da mais recente para a mais antiga, em uma tabela com o cabeçalho `| Data | RunID | Status | Demanda | Stack | Tentativas | Duração | Tokens Totais | Tokens E1 PLAN | ... | Tokens E5 GATE |`. Se o relatório não puder ser gerado, apenas um aviso é exibido e a execução não é interrompida.

## Códigos de saída

As Etapas 1 e 2 rodam como um loop autônomo (veja [Loop autônomo de especificação](#loop-autônomo-de-especificação)). O código `2` só ocorre quando o CRITIC ainda responde `SPEC_STATUS: REVISION_REQUIRED` (ou não grava o parecer) após `MC_MAX_ATTEMPTS` rodadas; corrija o plano e recomece pela Etapa 1.

| Código | Significado |
| :--- | :--- |
| `0` | `APPROVE_MERGE` (ou `-init`/`-setup` bem-sucedido) |
| `1` | Erro fatal ou circuit breaker acionado |
| `2` | Especificação bloqueada pelo CRITIC (Etapa 2) após esgotar `MC_MAX_ATTEMPTS` |
| `3` | `AMEND_TEST` — teste da Etapa 1 precisa de correção |
| `4` | `ESCALATE_PLANNER` |
| `5` | Limite de cota ou tokens atingido (estado gravado em `RESUME.env`, retomável com `-resume`) |
| `6` | Execução abortada pelo usuário com `[q]` no modo `-manual` (`ABORTED`) |
| `130` | Execução isolada (`-worktree`) interrompida por Ctrl-C ou SIGTERM |

## Testes

```bash
go test -v -race ./... && go vet ./... && go build -o makercycle ./cmd/makercycle
```

O código está dividido em pacotes dentro de `internal/`, com o ponto de entrada em `cmd/makercycle` e os templates embutidos (contratos dos agentes, perfis de esforço, `models.env`) em `internal/assets/`, que é a fonte única deles: edite-os ali, porque o `.makercycle/` deste repositório é só configuração local gerada pelo `makercycle -init` e fica no `.gitignore`. A skill oficial para assistentes continua em `skills/makercycle/` (caminho usado pelo `npx skills add`) e é embutida pelo `assets.go` na raiz do repositório (o `go:embed` só alcança arquivos abaixo do pacote que o declara). Os testes unitários ficam ao lado do código que cobrem, dentro de cada pacote. Os testes que precisam do binário inteiro ficam em `test/e2e`: os arquivos `cycle_*_test.go` rodam o binário real contra agentes falsos (veja `cycle_harness_test.go`) e verificam comportamento (prompts enviados, ordem das etapas, código de saída, arquivos gerados) em vez de procurar texto no código-fonte, e arquivos como `*_wiring_test.go`, `installers_test.go` e `regression_contracts_test.go` verificam os contratos do repositório (READMEs, `.gitignore`, workflows, templates). Helpers usados por vários pacotes ficam em `internal/testutil`. Arquivos temporários ficam fora do repositório (use `mktemp -d`).

## Licença

Distribuído sob a **Apache License 2.0**. Veja `LICENSE`.
