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

1. cria `.makercycle/{agents,config,state,telemetry}/` e extrai os contratos de agente para `.makercycle/agents/`. Arquivos existentes são **mantidos**; o `-force` sobrescreve somente `.makercycle/agents/*.md`;
2. cria `<docs>/demands/`, `<docs>/logs/`, `<docs>/references/` e `<docs>/comparisons/` (cada uma com `.gitkeep`) e grava o próprio log em `<docs>/logs/`;
3. provisiona `.makercycle/config/models.env`: um arquivo existente **nunca** é sobrescrito (nem com `-force`); caso contrário, é copiado de `~/.makercycle/config/models.env` quando este existir (herança global) ou gravado a partir do template embutido;
4. acrescenta `.makercycle/state/`, `.makercycle/telemetry/` e `.makercycle/config/secrets.env` ao `.gitignore`, e ignora o conteúdo de `<docs>/comparisons/` (idempotente; entradas equivalentes como `/.makercycle/state` são reconhecidas). Também copia `~/.makercycle/config/secrets.env` para o projeto quando ele ainda não tem um (`0600`; um arquivo já existente no projeto nunca é sobrescrito, nem com `-force`);
5. verifica no `$PATH` os binários configurados (e o `git`), mostrando `[OK]` ou `[AUSENTE]`. O `npx` só é exigido quando há skills declaradas;
6. instala as skills declaradas em `MC_*_SKILL` (todas, com `-force-skills`). Sem nenhuma declarada, a instalação de skills é ignorada. Uma skill conta como presente se existir uma pasta com o nome dela em `skills/`, `.agents/skills/`, `~/.claude/skills/` ou `~/.antigravity/skills/`, ou se o `skills-lock.json` a listar como origem;
7. conduz os mesmos cinco passos de configuração do `-setup`: `[1/5]` stack, `[2/5]` banco de dados, `[3/5]` Git e opções de execução, `[4/5]` chaves globais e `[5/5]` um resumo do que foi gravado em `.makercycle/config/project.env`;
8. se o projeto já tiver arquivos de código, executa o **SCAN** (Etapa 0, SCOUT) para gerar `<docs>/PROJECT_CONTEXT.md`. Sem chaves de API válidas o SCAN é ignorado com um aviso (conclua depois com `-setup`).

`-yes` (ou `-y`) aceita todas as propostas sem perguntar e imprime o que fez, instalações incluídas. Ele nunca exporta chaves de API. A herança do `secrets.env` também funciona no sentido inverso: veja `-save-global-keys` abaixo.

Termina com código `1` se faltar algum binário, a instalação de alguma skill falhar ou o SCAN não puder rodar.

#### `models.env` global (`-save-global`)

Ajuste o `.makercycle/config/models.env` uma vez e reaproveite em todo projeto novo:

```bash
makercycle -save-global   # copia .makercycle/config/models.env para ~/.makercycle/config/models.env
```

O arquivo é gravado de forma atômica com permissão `0600` (pasta `0700`) e sobrescreve qualquer cópia global anterior. Projetos novos inicializados com `makercycle -init` herdam automaticamente o `~/.makercycle/config/models.env`. Nunca coloque chaves de API nesse arquivo — elas ficam em `.makercycle/config/secrets.env` (ignorado pelo Git, `0600`).

#### Chaves de API globais (`-save-global-keys`)

```bash
makercycle -save-global-keys          # mescla as chaves deste projeto em ~/.makercycle/config/secrets.env
makercycle -save-global-keys -force   # o valor do projeto substitui um valor diferente da sua home
```

Os dois comandos tratam o arquivo global de formas diferentes. O `-save-global` **sobrescreve** o `models.env` global. O `-save-global-keys` **mescla** chave a chave: a que só existe na home continua lá e, quando os dois lados têm valores diferentes, a home vence, a menos que você passe `-force`. Só os nomes das chaves são impressos. Quando o `-save-global` termina e o projeto tem chaves que a home não tem, ele mostra uma `[DICA]` apontando para este comando. O `-setup` e o `-init` também perguntam (`[s/N]`, padrão não). Detalhes no [guia de configuração](docs/guides/pt-BR/01-configuration.md#chaves-globais).

### 2. Onboarding de projeto existente — `-setup` (Etapa 0)

```bash
makercycle -setup
```

Cria `<docs>/PROJECT_CONTEXT.md`, `<docs>/demands/INDEX.md`, `<docs>/demands/`, `<docs>/logs/` e `<docs>/references/`. Antes de chamar o SCOUT, executa os cinco passos listados no `-init`. Rodar de novo mostra os valores atuais e não repete as perguntas de stack e banco.

**Setup guiado de execução.** O `-setup` e o `-init` olham o projeto e propõem como executá-lo, com o motivo de cada linha, e perguntam uma vez só:

```text
[EXECUÇÃO] Configuração proposta para este projeto (1.240 arquivos, 186 mil linhas, 14 passam de 1.000 linhas; repositório git):
  Worktree isolado ............ sim   uma execução reprovada não deixa código pela metade no seu workspace
  Aplicar entrega aprovada .... sim   a entrega aprovada chega aos seus arquivos; sem isso ela fica em WORKTREE.patch
  CodeGraph (impacto) ......... sim   projeto grande (1.240 arquivos); instala com npm install -g @colbymchenry/codegraph; usa mais tokens por demanda
  Graphify (conhecimento) ..... não   falta uv, pipx ou pip (instale e rode makercycle -setup de novo)
  Caminhos proibidos .......... vendor/, build/
Aceitar? [S/n/e]  (Enter ou S: salvar | e: editar uma a uma | n: configurar depois):
```

`[S/n/e]`: Enter ou `S` grava tudo e roda as instalações listadas; `e` edita uma opção por vez; `n` não grava nem instala nada. Sem resposta (stdin fechado ou timeout), nada é gravado.

Como a proposta é montada:

- Um projeto é **grande** com mais de 200 arquivos de código, mais de 20.000 linhas, ou 3 ou mais arquivos com mais de 1.000 linhas.
- O **worktree** é proposto em projeto grande com repositório Git e ao menos um commit, e junto vem aplicar a entrega aprovada. Se a entrega conflitar com suas alterações locais, nada é aplicado e ela fica em `WORKTREE.patch`.
- **CodeGraph** e **Graphify** são propostos em projeto grande quando a ferramenta está instalada ou pode ser instalada. O CodeGraph usa `npm install -g @colbymchenry/codegraph` e depois `codegraph index .`. O Graphify usa o primeiro disponível entre `uv tool install graphify`, `pipx install graphify` e `pip install --user graphify`, e então `graphify update .`. Eles gravam `MC_GRAPH_ENABLED` e `MC_KNOWLEDGE_GRAPH_ENABLED` com as chaves `_BIN`, `_ARGS` e `_INDEX_CMD`.
- Os **caminhos proibidos** são as pastas que existem entre `vendor/`, `node_modules/`, `dist/` e `build/`.
- Um valor que você já definiu é mantido e marcado como `(atual)`.

Se uma ferramenta não puder ser instalada, a opção fica `false` e você recebe o link manual: https://github.com/colbymchenry/codegraph ou https://github.com/Graphify-Labs/graphify. Se só a primeira indexação falhar, a ferramenta continua habilitada e é reindexada a cada `-task`.

Cada resposta é gravada sozinha (`MC_ISOLATE_WORKTREE`, `MC_WORKTREE_APPLY_ON_APPROVE`, `MC_GRAPH_ENABLED`, `MC_KNOWLEDGE_GRAPH_ENABLED`, `MC_FORBIDDEN_PATHS`). Com `-setup` ou `-init`, as flags `-worktree`, `-graph` e `-knowledge-graph` (ou `=false`) definem a opção e a gravam. Num `-task` elas valem só para aquela execução. Para desfazer uma escolha, rode `makercycle -setup` de novo, edite o `project.env` ou passe `-graph=false` / `-worktree=false` na tarefa.

#### Projeto novo

Num diretório vazio, o `-init` e o `-setup` perguntam três coisas: stack, banco de dados e se devem criar o repositório Git. Nenhum agente é chamado, então o setup não gasta tokens.

- **Git:** com a sua confirmação, roda `git init` e faz um primeiro commit só com o `.gitignore`, o `.makercycle/config/project.env` e os `.gitkeep` das pastas de docs. Sem identidade do Git configurada, o commit não é feito e o comando para resolver é mostrado.
- **Contexto:** o `<docs>/PROJECT_CONTEXT.md` é escrito a partir das respostas, com o marcador `<!-- makercycle:context=inicial -->`. Um arquivo existente nunca é sobrescrito.
- **Primeira demanda:** o resumo termina com um comando pronto para copiar, como `makercycle -task "Criar a estrutura inicial em Go com SQLite: um exemplo funcional e um teste de fumaça"`.
- **Dicas:** no início de um `-task` em terminal, uma `[DICA]` de uma linha avisa, uma vez, quando o projeto cresceu o bastante para grafos e worktree, ou quando o contexto ainda é o inicial e já há código.

Para assistentes e CI, responda por flag:

```bash
makercycle -init -yes -stack go -db sqlite
```

`-stack` aceita `go`, `node-api`, `node-front`, `python` ou `rust`. `-db` aceita `postgres`, `sqlite`, `mysql`, `mongodb` ou `none`. As duas só valem com `-setup` ou `-init`. Com `-yes` e sem `-stack` num diretório vazio, a stack fica para depois.

### Detecção Automática e Personalização de Stack

O `-setup` e o `-init` inspecionam os arquivos na raiz do projeto, nesta ordem de prioridade:

| Marcador | Stack | Teste / tipos / lint |
| :--- | :--- | :--- |
| `go.mod` | Go | `go test -v -race ./...`, `go vet ./...`, `golangci-lint run` se existir `.golangci.yml`/`.yaml` |
| `Gemfile` com `gem 'rails'` | Ruby on Rails | `bundle exec rspec` se existir `spec/`, senão `bin/rails test`; `bundle exec rubocop` |
| `composer.json` | PHP | `vendor/bin/phpunit` se existir `phpunit.xml(.dist)`, senão `php -l` nos arquivos alterados; `vendor/bin/phpstan analyse --no-progress` se existir `phpstan.neon(.dist)` |
| `package.json` | Node.js, ou TypeScript + Node.js com `tsconfig.json` ou `typescript` | `scripts.test` e `scripts.lint` pelo `npm`, `pnpm`, `yarn` ou `bun` (conforme o lockfile); `npx tsc --noEmit` |
| `pyproject.toml`, `requirements.txt`, `setup.py`, `pytest.ini` | Python | `pytest`; `ruff check .` se o ruff estiver configurado |
| `Cargo.toml` | Rust | `cargo test`, `cargo build`, `cargo clippy` |
| `pom.xml` | Java (Maven) | `mvn test` |
| `build.gradle`, `build.gradle.kts` | Java/Kotlin (Gradle) | `./gradlew test` ou `gradle test` |
| `*.sln`, `*.csproj` | .NET | `dotnet test`, `dotnet build` |
| `Gemfile` sem Rails | Ruby | `bundle exec rspec` ou `bundle exec rake test` |

Frameworks conhecidos (`next`, `vite`, `@nestjs/core`, `react`, `laravel/framework`) só acrescentam um sufixo ao nome. Um `package.json` sem script de teste de verdade (ausente, ou o placeholder do `npm init`) faz o setup perguntar o comando em vez de gravar `npm test`. Quando o primeiro termo de um comando não está no `PATH`, você recebe um aviso.

A detecção mostra a evidência e pergunta antes de gravar:

```text
[STACK] Detectada: Go (go.mod) | testes: go test -v -race ./...
Confirmar esta stack como padrão do projeto? [S/n] (ou digite 'p' para personalizar): 
```

Enter ou `S` confirma; `p` (ou `n`) abre o menu de stacks. Com mais de uma stack no repositório, todas são listadas, Enter fica com a primeira e as outras vão para `MC_STACK_ALTERNATIVES`. Resposta errada pergunta de novo e, na terceira, vale o padrão. Sem nada detectado, abre o menu de presets. A configuração é gravada em `.makercycle/config/project.env`:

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

O menu do `-select-stack` lista os mesmos presets do `-setup`:

```text
Qual stack deve ser utilizada nesta execução?
  [1] Projeto Atual (Auto-detectado): Go
  [2] Go
  [3] Node.js / TypeScript (Backend API)
  [4] Node.js / TypeScript (Frontend)
  [5] Python
  [6] Rust
  [7] Personalizada
Escolha uma opção (1-7) [Enter = 1]: 
```

Pressionar Enter fica com a opção `1`. Sem stack salva, a detectada na pasta ocupa esse lugar; sem nenhuma detectada, a lista começa nos presets e é preciso escolher uma. Você também pode editar o `.makercycle/config/project.env` à mão.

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

### Comparar alternativas (`-compare`)

Quando há mais de um jeito de construir algo, o `makercycle` pode construir todos e comparar. Ele roda um ciclo completo por alternativa em worktrees separados, pontua numa matriz de decisão e implementa a vencedora com um ciclo novo. Custa cerca de um ciclo por alternativa, mais a comparação e o ciclo final, e a estimativa aparece antes.

```bash
makercycle -task "Adicionar cache" -compare -alt "A: Redis" -alt "B: LRU em memória"
makercycle -task "Adicionar cache" -ref cache.md -compare-only   # para no relatório
makercycle -decide B                                             # implementa depois
```

- `-compare`: compara as alternativas de uma seção `## Alternativas` numa referência.
- `-alt "<rótulo>: <descrição>"`: declara uma alternativa na linha de comando e já ativa o `-compare`.
- `-goal "<texto>"`: o que a escolha precisa atender; é daí que saem os pesos.
- `-sim "<nome>: <comando>"`: roda em cada alternativa aprovada.
- `-compare-only`: grava o relatório e para. `-decide <rótulo>` implementa a escolha.
- `-no-compare`: ignora as alternativas detectadas e roda a demanda como está.

Os resultados ficam em `<docs>/comparisons/`. O código de saída `8` indica que nenhuma alternativa foi aprovada. Veja [Comparar alternativas](docs/guides/pt-BR/05-compare-alternatives.md).

### 4. Testar combinações de modelos

Edite `.makercycle/config/models.env` ou sobrescreva via variáveis de ambiente (veja detalhes completos na seção [Personalização de Modelos](docs/guides/pt-BR/01-configuration.md#personalização-de-modelos)):

```bash
MC_MAKER_MODEL="GPT-OSS 120B (Medium)" makercycle -task "Adicionar paginação por cursor"
```

Cada agente tem `MC_<AGENTE>_BIN`, `_MODEL` e `_ARGS` (flags extras do CLI, ex.: permissões necessárias no modo headless). `--dangerously-skip-permissions` desativa os prompts de permissão: use apenas em repositório confiável.

## Documentação

Os guias detalhados ficam em [`docs/guides/pt-BR/`](docs/guides/pt-BR/):

- [Configuração](docs/guides/pt-BR/01-configuration.md): Modelos por etapa, autenticação, segredos, auditoria cruzada e esforço do planejamento.
- [Grafo de impacto e grafo de conhecimento](docs/guides/pt-BR/02-impact-and-knowledge.md): Mapa de impacto, caminhos proibidos, experimento A/B e Graphify.
- [Assistentes de IA e execução isolada](docs/guides/pt-BR/03-assistants-and-worktree.md): Skill oficial, progresso em tempo real, `-refine` e `-worktree`.
- [Referência](docs/guides/pt-BR/04-reference.md): Arquivos gerados e códigos de saída.
- [Comparar alternativas](docs/guides/pt-BR/05-compare-alternatives.md): `-compare`, a matriz de decisão, simulações e `-decide`.

## Testes

```bash
go test -v -race ./... && go vet ./... && go build -o makercycle ./cmd/makercycle
```

O código está dividido em pacotes dentro de `internal/`, com o ponto de entrada em `cmd/makercycle` e os templates embutidos (contratos dos agentes, perfis de esforço, `models.env`) em `internal/assets/`, que é a fonte única deles: edite-os ali, porque o `.makercycle/` deste repositório é só configuração local gerada pelo `makercycle -init` e fica no `.gitignore`. A skill oficial para assistentes continua em `skills/makercycle/` (caminho usado pelo `npx skills add`) e é embutida pelo `assets.go` na raiz do repositório (o `go:embed` só alcança arquivos abaixo do pacote que o declara). Os testes unitários ficam ao lado do código que cobrem, dentro de cada pacote. Os testes que precisam do binário inteiro ficam em `test/e2e`: os arquivos `cycle_*_test.go` rodam o binário real contra agentes falsos (veja `cycle_harness_test.go`) e verificam comportamento (prompts enviados, ordem das etapas, código de saída, arquivos gerados) em vez de procurar texto no código-fonte, e arquivos como `*_wiring_test.go`, `installers_test.go` e `regression_contracts_test.go` verificam os contratos do repositório (READMEs, `.gitignore`, workflows, templates). Helpers usados por vários pacotes ficam em `internal/testutil`. Arquivos temporários ficam fora do repositório (use `mktemp -d`).

## Licença

Distribuído sob a **Apache License 2.0**. Veja `LICENSE`.
