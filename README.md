[Português (Brasil)](README.pt-BR.md)

# MakerCycle

Autonomous multi-agent CLI orchestrator for closed-loop software engineering (SCAN → PLAN → CHALLENGE → MAKE → VERIFY → GATE). Spec-driven, strict TDD and automated security auditing. Written in Go with **zero external dependencies** (standard library only).

## One Cycle, Six Stages

**MakerCycle (`makercycle`)** is the complete cycle. Each internal phase is a **Stage**:

| Stage | Name | Agent | Client | Default Model | What it does |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 0 | `SCAN` | `SCOUT` | `claude` | `opus` | Maps an existing project and consolidates its documentation into `<docs>/PROJECT_CONTEXT.md`. |
| 1 | `PLAN` | `PLANNER` | `claude` | `opus` | Incremental planning (`obra/superpowers`) and automated tests in `RED` state. |
| 2 | `CHALLENGE` | `CRITIC` | `agy` | `Gemini 3.8 Flash (Medium)` | Cold critical review and global invariants (`google/elephant-goldfish-model`). |
| 3 | `MAKE` | `MAKER` | `agy` | `Gemini 3.8 Flash (High)` | Implementation in a sanitized (*stateless*) context. |
| 4 | `VERIFY: CHECK` / `VERIFY: HARDEN` | `AUDITOR` | `agy` *(4B)* | `Gemini 3.8 Flash (Medium)` *(4B)* | Deterministic stack suite (4A) + AppSec audit of the `git diff` (4B, `cloudflare/security-audit-skill`). |
| 5 | `GATE` | `GATEKEEPER` | `agy` | `Gemini 3.8 Flash (High)` | Semantic judgment, token accounting and *Circuit Breaker* (`max-attempts`). |

> **Note:** In Stage 4 (`VERIFY`), phase 4A (`CHECK`) runs deterministic local stack tests and linters (no LLM), while phase 4B (`HARDEN`) executes the AppSec audit with the `AUDITOR` agent using the indicated client and model.

Stages 3 → 4 → 5 run as a closed loop until the GATEKEEPER approves, asks for a test amendment, escalates to the planner, or the attempt limit trips.

## Requirements

- **Go 1.22+** *(only to build from source or run with `makercycle`; not needed when using the installers)*
- **Git** (used for repository state and `git diff` security audits)
- **At least one AI agent CLI** installed and configured (e.g., `claude`, `gemini`, `codex`, `opencode` — freely configurable per stage in `.makercycle/config/models.env`)
- **Node.js / `npx`** *(optional)*: required only when running `-init` to automatically install external skills configured in `models.env

## Installation

**With Go (recommended)** *(requires Go 1.22+)*

```bash
go install github.com/operafex/makercycle/cmd/makercycle@latest
```

The binary is placed in `$(go env GOPATH)/bin` (usually `~/go/bin`). Add that folder to your `PATH` (zsh shown; on bash use `~/.bashrc`), check the binary and initialize your project:

```bash
echo 'export PATH="$PATH:$(go env GOPATH)/bin"' >> ~/.zshrc
source ~/.zshrc
which makercycle
makercycle -init
```


**Without Go** — pre-built binaries are published on every release for `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, `windows/amd64` and `windows/arm64`. Use the one-line installer for your system:

*macOS / Linux*

```bash
curl -fsSL https://raw.githubusercontent.com/operafex/makercycle/main/install.sh | sh
```

*Windows (PowerShell)*

```powershell
irm https://raw.githubusercontent.com/operafex/makercycle/main/install.ps1 | iex
```

The installers download the binary for your OS/architecture from GitHub Releases, **verify its SHA-256 against `checksums.txt`** (aborting on mismatch), install it and add the folder to your `PATH`.

| Variable | Default | Purpose |
| :--- | :--- | :--- |
| `MAKERCYCLE_VERSION` | `latest` | Pin a release, e.g. `MAKERCYCLE_VERSION=v0.2.0` (format `vX.Y.Z[-pre]`) |
| `MAKERCYCLE_INSTALL_DIR` | `~/.local/bin` (macOS/Linux) · `%LOCALAPPDATA%\Programs\makercycle` (Windows) | Where the binary is installed |

Verify the installation:

```bash
makercycle -version
```

## Quick Start

### 1. Initialize in one command — `makercycle -init`

```bash
makercycle -init                # provision the project (safe to re-run)
makercycle -init -force         # also restore the agent contracts to the embedded templates
makercycle -init -force-skills  # also reinstall/update every skill
```

The binary is self-contained: the agent contracts (`.makercycle/agents/*.md`) and the `models.env` template are embedded in it. `makercycle -init`:

1. creates `.makercycle/{agents,config,state,telemetry}/` and extracts the six agent contracts to `.makercycle/agents/`. Existing files are **kept**; `-force` overwrites only `.makercycle/agents/*.md`;
2. creates `<docs>/demands/`, `<docs>/logs/` and `<docs>/references/` (each with a `.gitkeep`) and writes its own log to `<docs>/logs/`;
3. provisions `.makercycle/config/models.env`: an existing file is **never** overwritten (not even with `-force`); otherwise it is copied from `~/.makercycle/config/models.env` when that file exists (global inheritance), or written from the embedded template;
4. appends `.makercycle/state/`, `.makercycle/telemetry/` and `.makercycle/config/secrets.env` to `.gitignore` (idempotent; equivalent entries such as `/.makercycle/state` are recognized). It also copies `~/.makercycle/config/secrets.env` into the project when it has none (`0600`; an existing project file is never overwritten, not even with `-force`);
5. checks that the configured binaries (and `git`) are on your `$PATH` (`[OK]` / `[AUSENTE]`). `npx` is only required when skills are declared;
6. installs the skills declared in `MC_*_SKILL` (all of them with `-force-skills`). If none is declared, skill installation is skipped. A skill counts as present if a folder with its name exists in `skills/`, `.agents/skills/`, `~/.claude/skills/` or `~/.antigravity/skills/`, or if `skills-lock.json` lists it as a source;
7. detects and confirms the project stack (saved to `.makercycle/config/project.env`);
8. if the project already has source files, runs the **SCAN** (Stage 0, SCOUT) to generate `<docs>/PROJECT_CONTEXT.md`. Without valid API keys the SCAN is skipped with a warning (finish later with `-setup`).

It exits with code `1` if a binary is missing, a skill failed to install or the SCAN could not run.

#### Global `models.env` (`-save-global`)

Tune `.makercycle/config/models.env` once, then reuse it in every new project:

```bash
makercycle -save-global   # copies .makercycle/config/models.env to ~/.makercycle/config/models.env
```

The file is written atomically with mode `0600` (folder `0700`) and overwrites any previous global copy. New projects initialized with `makercycle -init` inherit `~/.makercycle/config/models.env` automatically. Never put API keys in this file — they belong in `.makercycle/config/secrets.env` (ignored by Git, `0600`).

### 2. Onboard an existing project — `-setup` (Stage 0)

```bash
makercycle -setup
```

Creates `<docs>/PROJECT_CONTEXT.md`, `<docs>/demands/INDEX.md`, `<docs>/demands/`, `<docs>/logs/` and `<docs>/references/`.

**Guided graph setup.** After the stack (and the database, if asked), `-setup` asks one question: `[GRAFOS] Do you want to enable CodeGraph (code/SQL) and Graphify (documentation and history)? (Recommended) [S/n]`. Enter means yes. Each tool is handled on its own, so one failing does not block the other:

- **CodeGraph** (impact graph): if `codegraph` is not on your `PATH` and `npm` is, it runs `npm install -g @colbymchenry/codegraph`, then `codegraph index .`. It writes `MC_GRAPH_ENABLED="true"`, `MC_GRAPH_BIN`, `MC_GRAPH_ARGS` and `MC_GRAPH_INDEX_CMD` to `.makercycle/config/project.env`.
- **Graphify** (knowledge graph): if `graphify` is missing, it tries whichever of `uv tool install graphify`, `pipx install graphify` or `pip install --user graphify` you have, in that order, then runs `graphify update .`. It writes `MC_KNOWLEDGE_GRAPH_ENABLED="true"`, `MC_KNOWLEDGE_GRAPH_BIN`, `MC_KNOWLEDGE_GRAPH_ARGS` and `MC_KNOWLEDGE_GRAPH_INDEX_CMD`.
- If a tool can't be installed, `-setup` warns you, writes `false` for its flag (only if the key isn't already set) and links to the manual install: https://github.com/colbymchenry/codegraph and https://github.com/Graphify-Labs/graphify. If only the first indexing fails, the tool stays enabled and is reindexed on every `-task`.
- Answering `n` writes `MC_GRAPH_ENABLED="false"` and `MC_KNOWLEDGE_GRAPH_ENABLED="false"` (existing keys are kept) and installs nothing.
- With no answer (non-interactive terminal or timeout), nothing is installed and nothing is written. Run `makercycle -setup` again to enable the graphs.

### Auto-Detected & Custom Stacks

When running `-setup`, `makercycle` deterministically inspects markers in the project root:
- `go.mod` → Go (`go test -v -race ./...`, `go vet ./...`, and `golangci-lint run` if `.golangci.yml` or `.golangci.yaml` exists);
- `Gemfile` with `gem 'rails'` → Ruby on Rails (`bundle exec rspec` if `spec/` directory exists, otherwise `bin/rails test`, plus `bundle exec rubocop`);
- `composer.json` → PHP (`vendor/bin/phpunit` if `phpunit.xml` or `phpunit.xml.dist` exists, otherwise a `php -l` syntax check on changed PHP files; `vendor/bin/phpstan analyse --no-progress` if `phpstan.neon` or `phpstan.neon.dist` exists). Priority: Go, Rails, PHP, then Node.js;
- `package.json` → Node.js or TypeScript + Node.js (if `tsconfig.json` exists or `typescript` is in dependencies/devDependencies; `npm run lint` if `lint` is defined in `scripts`).

During `-setup`, the detected stack is shown and you are asked to confirm it before anything is written:

```text
[STACK] Detectada: Go (testes: go test -v -race ./...)
Confirmar esta stack como padrão do projeto? [S/n] (ou digite 'p' para personalizar): 
```

Enter, `S` or `s` confirms the detected stack; `p` (or `n`) opens the stack menu so you can pick a different stack; any other answer aborts the setup without writing. When no stack is detected, no question is asked. The `SCOUT` agent then confirms or refines the stack, and the configuration is saved to `.makercycle/config/project.env`:

```env
MC_STACK_NAME="Go"
MC_TEST_CMD="go test -v -race ./..."
MC_TYPE_CMD="go vet ./..."
MC_LINT_CMD=""
```

When you start a demand with `-task`, `-stage` or `-demand`, `makercycle` uses the stack saved in `.makercycle/config/project.env` silently — no stack confirmation is required on each run:

```text
[INFO] Stack do projeto: Go (via project.env)
```

To change the stack, pass `-select-stack`: it opens the menu even when `project.env` is valid and saves your choice. The menu also opens automatically when `project.env` is missing or incomplete.

```bash
makercycle -task "Implement JWT authentication" -select-stack
```

The `-select-stack` menu looks like this:

```text
Qual stack deve ser utilizada nesta execução?
  [1] Projeto Atual (Auto-detectado): Go
  [2] Ruby on Rails
  [3] Go
  [4] TypeScript + Node.js
  [5] Personalizada
Escolha uma opção (1-5) [Enter = 1]: 
```

Pressing Enter defaults to option `1`. If `.makercycle/config/project.env` is missing or incomplete, a warning is displayed and the manual menu (options 1 to 4) is presented as fallback, and the chosen stack is saved. You can also edit `.makercycle/config/project.env` manually to override commands or configure custom stacks (such as Python, Java, or Makefile).

### 3. Run a new demand — `-task` (Stages 1 to 5)

```bash
makercycle -task "Implement JWT authentication with refresh tokens"
```

Enrich the demand with material from `<docs>/references/` using `-ref` (repeatable). Each file is validated up front and handed to the PLANNER as `@path`, so it is read before planning:

```bash
makercycle -task "Implement JWT authentication with refresh tokens" \
  -ref auth-spec.md -ref docs/references/openapi.yaml
```

`-ref` accepts either a path (relative to the current directory or absolute) or just a file name inside `<docs>/references/` (follows `-docs-dir` / `MC_DOCS_DIR`). A missing file aborts before any agent runs. `-ref` only affects Stage 1, so it is ignored (with a warning) when you start with `-stage 2` or later.

Start from a later Stage with `-stage`:

```bash
makercycle -stage 2    # CHALLENGE onwards (reuses existing .makercycle/state/PLAN.md / tests)
makercycle -stage 3    # MAKE onwards
```

### Autonomous specification loop

Stages 1 (PLANNER) and 2 (CRITIC) run as a closed loop. When the CRITIC writes `SPEC_STATUS: REVISION_REQUIRED`, Stage 1 is re-run automatically: the PLANNER receives `@.makercycle/state/SPEC_REVIEW.md` and must fix `PLAN.md`, `TEST_CASES.md` and the RED tests. The loop repeats until the CRITIC approves (`SPEC_STATUS: APPROVED`) or `MC_MAX_ATTEMPTS` / `-max-attempts` rounds are used up. Each retry prints:

```text
[AVISO] CRITIC solicitou revisão. Reexecutando Etapa 1 (Tentativa 2/3)...
```

Exit code `2` only occurs when the attempts are exhausted. Tokens from every round (including one interrupted by quota) are added to the run total.

### Resuming Execution & Connecting Existing Demands

You can resume interrupted runs or connect existing demands:

- `-resume`: Restores the exact execution state saved in `.makercycle/state/RESUME.env` when a run is paused (e.g. on quota limits).
- `-stage <1..5>`: Starts execution at any stage (1 to 5).
- `-demand <file.md>`: Connects an existing demand from `<docsDir>/demands/` (e.g. `-demand 2026-11-17-feature.md`) without creating a duplicate record.

### Manual review mode (`-manual`)

With `-manual`, MakerCycle pauses at the end of every stage so you can review the artifact, edit it, and decide what happens next:

```bash
makercycle -task "Add endpoint X" -manual
makercycle -task -manual "Add endpoint X"   # the flag may appear anywhere
makercycle -resume -manual
```

Stages that pause and the artifact to review:

| Stage | Artifact |
| :--- | :--- |
| E0 SCAN (`-setup`) | `<docsDir>/PROJECT_CONTEXT.md` |
| E1 PLAN | `.makercycle/state/PLAN.md` |
| E2 CHALLENGE | `.makercycle/state/SPEC_REVIEW.md` |
| E3 MAKE | `git diff` |
| E4A VERIFY: CHECK | `.makercycle/state/VERIFY_REPORT.md` |
| E4B VERIFY: HARDEN | `.makercycle/state/SECURITY_REPORT.md` |

Keys at each pause:

- `[Enter]` / `[c]`: continue to the next stage (edited artifacts are reloaded).
- `[r]`: redo the stage, with optional one-line feedback appended to the agent prompt (E4A has no LLM, so it only re-runs the checks).
- `[s]`: save a checkpoint and exit with code `0`. `RESUME.env` stores the manual mode (status `MANUAL_PAUSED`); continue with `makercycle -resume`. Use `-resume -manual=false` to turn the mode off on resume.
- `[q]`: abort. The run is recorded as `ABORTED` in `runs.csv`/`TELEMETRY.md` and in the demand, and the exit code is `6`.

`-manual` requires an interactive terminal: if standard input is closed (pipe, `< /dev/null`), the first pause fails with a clear error. A stage that fails (quota or error) does not pause.

### 4. Try different model combinations

Edit `.makercycle/config/models.env` or override with environment variables (see full details in the [Model Customization](#model-customization) section):

```bash
MC_MAKER_MODEL="GPT-OSS 120B (Medium)" makercycle -task "Add cursor pagination"
```

Each agent has `MC_<AGENT>_BIN`, `_MODEL` and `_ARGS` (extra CLI flags, e.g. permission flags needed for headless mode). `--dangerously-skip-permissions` disables permission prompts: use it only in trusted repositories.

## Model Customization

Default CLI clients, models, and parameters for each agent are centralized and customized in:

📁 **`.makercycle/config/models.env`**

This file is automatically loaded on `makercycle` startup and can be committed to the repository to share project defaults.

### Configuration Variables per Agent

Each agent has dedicated environment variables to configure its CLI binary (`_BIN`), model (`_MODEL`), extra CLI arguments (`_ARGS`), and skill (`_SKILL` when applicable):

| Stage | Agent | Client / Binary | Model | Extra Arguments | Skill |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 0 | `SCOUT` | `MC_SCOUT_BIN` | `MC_SCOUT_MODEL` | `MC_SCOUT_ARGS` | — |
| 1 | `PLANNER` | `MC_PLANNER_BIN` | `MC_PLANNER_MODEL` | `MC_PLANNER_ARGS` | `MC_PLANNER_SKILL` |
| 2 | `CRITIC` | `MC_CRITIC_BIN` | `MC_CRITIC_MODEL` | `MC_CRITIC_ARGS` | `MC_CRITIC_SKILL` |
| 3 | `MAKER` | `MC_MAKER_BIN` | `MC_MAKER_MODEL` | `MC_MAKER_ARGS` | — |
| 4B | `AUDITOR` | `MC_AUDITOR_BIN` | `MC_AUDITOR_MODEL` | `MC_AUDITOR_ARGS` | `MC_AUDITOR_SKILL` |
| 5 | `GATEKEEPER` | `MC_GATEKEEPER_BIN` | `MC_GATEKEEPER_MODEL` | `MC_GATEKEEPER_ARGS` | — |

In addition to agents, `.makercycle/config/models.env` manages global loop settings:
- `MC_MAX_ATTEMPTS`: Maximum attempts in the correction loop before circuit breaker trips (default: `3`).
- `MC_DEFAULT_DOCS_DIR`: Default documentation directory (default: `docs`).

### Authentication & OmniRoute Fallback

By default (`MC_AUTH_MODE="api_key"`, set in `.makercycle/config/models.env`), agents authenticate with provider API keys that live **exclusively** in `.makercycle/config/secrets.env` (git-ignored, written with `0600` permissions), isolating costs per project:
- `ANTHROPIC_API_KEY`: Anthropic key (`MC_API_KEY` is accepted as an alias).
- `OPENAI_API_KEY`: OpenAI key.
- `GEMINI_API_KEY`: Google Gemini key.

All configured keys are injected into every agent subprocess. The `api_key` pre-flight check requires at least one of them (environment variables take precedence over the file). `makercycle` prints a warning if any API key is found in the versioned `.makercycle/config/models.env`.

When token or quota limits are reached, `makercycle` can transparently route requests through `OmniRoute`:
- `MC_OMNIROUTE_ENABLED`: Enables automatic OmniRoute fallback when set to `true` (default: `false`).
- `MC_OMNIROUTE_URL`: OmniRoute server address (default: `http://localhost:20128`).
- `MC_OMNIROUTE_MODEL`: Model routed via OmniRoute (default: `claude-sonnet-4-6`).

### Secrets & configuration precedence

Configuration lives in three files under `.makercycle/config/`:

| File | Versioned? | Holds |
| :--- | :--- | :--- |
| `project.env` | yes | Stack and commands (`MC_STACK_NAME`, `MC_TEST_CMD`, …) and docs settings |
| `models.env` | yes | Agent models, binaries, args and skills (`MC_<AGENT>_*`) |
| `secrets.env` | **no** (git-ignored, `0600`) | API keys only |

On `makercycle -init`, `~/.makercycle/config/secrets.env` is copied into the project when the project has none, so a key configured once in your home directory works in every new project. Values are never printed or logged — only variable names appear in warnings.

Variables are loaded in this order, each layer overriding the previous ones: `project.env -> models.env -> secrets.env -> exported OS variables`. A non-empty variable already exported in your shell always wins, and an empty value never erases one from a lower layer. If a versioned file still contains API keys, `makercycle` warns you on every run and asks you to move them to `secrets.env`.

### Cross-Auditing (Multi-LLM)

Use up to 5 different models across the stages. It is strongly recommended to use at least 2 distinct providers — e.g. Anthropic for the MAKER and OpenAI/Gemini for the GATEKEEPER — to avoid confirmation bias when auditing the code. Configure each stage through `MC_<AGENT>_BIN` / `MC_<AGENT>_MODEL` in `.makercycle/config/models.env`, and store the matching provider keys in `.makercycle/config/secrets.env` (git-ignored, `0600`).

### How to Customize

Configuration precedence is: **CLI Flags > Environment Variables > `.makercycle/config/models.env` > Hardcoded defaults**.

1. **Edit `.makercycle/config/models.env` directly** (recommended for persistent project defaults):
   ```env
   # Example: customize Stage 3 and Stage 5 models
   MC_MAKER_MODEL="Gemini 3.8 Flash (High)"
   MC_GATEKEEPER_MODEL="Gemini 3.8 Flash (High)"
   ```

2. **Override via environment variables** (ideal for a single run without touching config files):
   ```bash
   MC_MAKER_MODEL="GPT-OSS 120B (Medium)" makercycle -task "Add cursor pagination"
   ```

3. **Override via CLI flags**:
   ```bash
   makercycle -maker-model "Gemini 3.8 Flash (High)" -gatekeeper-model "Gemini 3.8 Flash (High)" -task "Add cursor pagination"
   ```

## Planning effort (MC_PLAN_EFFORT)

By default the PLANNER writes the plan the same way for every project. `MC_PLAN_EFFORT` lets you ask for more structure when the change is bigger.

| Level | What changes |
| :--- | :--- |
| `low` (default) | Nothing. Same flow and same prompts as before. |
| `medium` | The `PLAN.md` follows a fixed outline (Metadata, Motivation and Context, Requirements and Scenarios, Technical Approach, Regression Impact, Tasks), and every Task lists the files it will create or modify under `Arquivos:`. |
| `high` | Everything in `medium`, plus a cap on how many files one Task may list. The CRITIC rejects any plan that goes over the cap. |

`MC_PLAN_MAX_FILES` sets that cap. It only applies to `high`, defaults to `5`, and must be an integer greater than zero. A bad value for it, or an unknown `MC_PLAN_EFFORT`, stops the run before Stage 1.

With `medium` or `high`, the `Arquivos:` list becomes the MAKER's write scope. The MAKER can read any file in the repository, but it may only create or modify the files listed for the Task it is working on. The AUDITOR and the GATEKEEPER compare the `git diff` against those lists and flag anything outside them.

There is no CLI flag for this. Set it in `.makercycle/config/models.env`, or override it for a single run with an environment variable, which always wins over the file:

```bash
MC_PLAN_EFFORT=high MC_PLAN_MAX_FILES=4 makercycle -task "Add cursor pagination"
```

### Editorial review (Humanizer)

The second line of `PLAN.md` is `HUMANIZER: REQUIRED` when the delivery has end-user text (interface copy, messages, READMEs, docs), or `HUMANIZER: NONE` for code-only work. Only when it is `REQUIRED` does the GATEKEEPER also review that text for clarity, rhythm and natural wording in PT-BR, without changing facts, numbers, links, requirements or code behavior. It records the result in `DECISION.md`. A style-only suggestion never blocks the merge. A plan from an older version, without that line, is treated as `NONE`.

The guidelines come from `.makercycle/skills/humanizer/SKILL.md`, a pinned copy of [blader/humanizer](https://github.com/blader/humanizer) v4.0.0 (MIT). If the file is missing, the GATEKEEPER still does the review, just without the reference to it.

### Plan telemetry

`runs.csv` gains four columns at the end: `PlanEffort`, `PlanTasks`, `PlanTasksOverLimit` and `SpecRounds` (PLAN to CHALLENGE rounds). The first eleven columns keep their names and positions, and an older `runs.csv` is upgraded automatically on the next run. `TELEMETRY.md` adds a `Telemetria do Plano` section after the run history, listing only the runs that recorded an effort level. Runs from `-setup` leave these columns empty.

## Impact graph & legacy protection

Big or legacy repositories hurt the PLANNER most: it maps the blast radius from memory, and the CRITIC only audits what the plan declared. This section adds three opt-in tools: an impact map built by an external code-graph CLI, a list of paths no stage may touch, and an A/B mode to measure whether the graph pays off. With none of them configured, prompts and banners are identical to before.

### Impact map (`-graph`)

`-graph` (or `MC_GRAPH_ENABLED=true`) generates `.makercycle/state/IMPACT.md` before the PLANNER runs. An explicit `-graph` or `-graph=false` wins over the environment. The map is only generated when the run starts at Stage 1.

`makercycle` does not ship a graph engine. It calls any CLI that can answer an impact query with JSON:

| Key | What it does |
| :--- | :--- |
| `MC_GRAPH_BIN` | The graph binary, looked up in your `PATH`. |
| `MC_GRAPH_ARGS` | Arguments for one query, with `{{TARGET}}` replaced by the target. Default: `impact --json {{TARGET}}`. Without the placeholder, the target is appended at the end. |
| `MC_GRAPH_INDEX_CMD` | Command that (re)builds the graph index, for example `codegraph index .`. Optional. |

The parser accepts the usual JSON shapes: keys such as `callers`, `dependents`, `affected`, `tests` or `files`, at any depth, with plain paths or objects carrying `file`, `path` or `file_path`. A `:line` suffix is dropped, and test files always land under "Testes relacionados".

How a run goes:

1. The index is fresh when `.makercycle/state/GRAPH_INDEX_HEAD` holds the current `HEAD` and the working tree is clean. `.makercycle/` and the docs folder are ignored in that check. A stale index is rebuilt with `MC_GRAPH_INDEX_CMD`, and the stamp is rewritten afterwards. Without that command, the run aborts and tells you how to reindex and write the stamp (`git rev-parse HEAD > .makercycle/state/GRAPH_INDEX_HEAD`).
2. `makercycle` picks 2 to 5 targets from the demand: existing file paths and symbols written between backticks, such as `` `Issue#visible?` ``. If it finds fewer than 2, a short PLANNER step writes `.makercycle/state/IMPACT_TARGETS.md` with its best guesses.
3. It runs one query per target, 60 seconds in total.
4. The PLANNER receives `@.makercycle/state/IMPACT.md` and uses it to fill `Arquivos:` and `## Impacto de Regressão`. The CRITIC returns `SPEC_STATUS: REVISION_REQUIRED` when the plan ignores a listed dependent with no test and no written justification.

If the binary is not set or not in `PATH`, the directory is not a git repository, or every query fails, the run prints a warning and continues without `IMPACT.md`. A failure on just some targets is listed under "Avisos" in the file.

`IMPACT.md` is just a structural hint. Static analysis cannot see reflection, metaprogramming (Ruby's `send`, `define_method`, `method_missing` and callbacks), dependency injection or templates (PHP views, events and dynamically loaded controllers). The file says so itself, and the stages are told to confirm critical dependents in the code and the tests.

A setup for a Rails project could look like this in `.makercycle/config/project.env`. `codegraph` stands in for whatever graph CLI you use:

```env
MC_GRAPH_ENABLED="true"
MC_GRAPH_BIN="codegraph"
MC_GRAPH_ARGS="impact --json {{TARGET}}"
MC_GRAPH_INDEX_CMD="codegraph index ."
MC_FORBIDDEN_PATHS="vendor/,db/schema.rb"
```

### Forbidden paths (`MC_FORBIDDEN_PATHS`)

A comma-separated list of paths relative to the repository root. A trailing `/` marks a folder (`vendor/`). Without it, the entry matches that exact file or a folder with that name (`db/schema.rb`, `legacy/billing`). Matching is case-sensitive. Globs, absolute paths, `..` and the repository root are rejected, and the run stops before Stage 1.

Every stage gets the rule:

- For the PLANNER and CRITIC, the plan may not list or change those paths in `Arquivos:`. The CRITIC rejects the spec if it does.
- The MAKER can read them, but must not create, edit or delete anything there.
- In Stage 4A, `makercycle` itself compares the changed files (against `HEAD`, plus untracked ones) with the list. On a hit, it writes `FORBIDDEN_PATHS_TOUCHED: true` and the offending files to `VERIFY_REPORT.md` and sets `ALL_CHECKS_PASSED: false`.
- The AUDITOR reports each touched file as a `HIGH` finding with `SEC_STATUS: VULNERABILITY_FOUND`.
- The GATEKEEPER returns `DECISION: RETRY_EXECUTION`, or `DECISION: ESCALATE_PLANNER` when `ATTEMPT >= max_attempts`.

No new verdict exists: a violation travels through the same decisions as any other failure. It works together with `-manual`, where the 4A result is part of what you review.

### A/B experiment (`-ab-arm`)

To compare setups on the same demand, for example the same plan effort with and without the graph, run each setup as an "arm":

```bash
makercycle -task "Fix the issue filter" -ab-arm A-high-sem-grafo -ab-expected app/models/issue.rb,app/models/query.rb
MC_GRAPH_BIN=codegraph makercycle -task "Fix the issue filter" -graph -ab-arm B-high-codegraph -ab-expected app/models/issue.rb,app/models/query.rb
```

| Flag | What it does |
| :--- | :--- |
| `-ab-arm` | Arm name. Required, and it turns the recording on. Letters, digits, `.`, `_` and `-`, up to 64 characters. |
| `-ab-dir` | Where records go. It must be **outside** the target repository so the experiment never pollutes the `git diff` being measured. Default: `~/.makercycle/experiments/<repo>/<YYYY-MM-DD>/`. |
| `-ab-expected` | Comma-separated answer key: the files the change should really touch. Used for recall and precision of `IMPACT.md`. |

Each run is saved once, at the end, whatever the outcome (approved, rejected, paused or aborted):

```text
<ab-dir>/
├── SCORES.csv                 # one row per run, all arms
├── RELATORIO.md               # comparison, rebuilt after every run
└── <arm>/<run-id>/
    ├── MANIFEST.json          # repo, HEAD, demand, answer key, arm, versions, models, effort
    ├── git.diff
    ├── IMPACT.md, PLAN.md, TEST_CASES.md, SPEC_REVIEW.md, DECISION.md
    └── execucao.log
```

Artifacts are copied as read-only files and are never overwritten. An artifact that does not exist is listed in `missing_artifacts` in the manifest. `SCORES.csv` records tokens, duration, graph time, PLAN to CHALLENGE rounds, files changed outside the `Arquivos:` lists, forbidden paths touched and the final status. `RELATORIO.md` compares the arms against the first one in alphabetical order, so name your baseline `A-...`. It checks the PRD targets: recall of `IMPACT.md` of at least 80%, precision of at least 50%, graph queries under 60 seconds and tokens up to 1.5x the baseline.

### Legacy PHP projects

A `composer.json` in the project root is detected as PHP, after Go and Rails and before Node.js. If `phpunit.xml` or `phpunit.xml.dist` exists, the test command is `vendor/bin/phpunit`; if `phpstan.neon` or `phpstan.neon.dist` exists, lint is `vendor/bin/phpstan analyse --no-progress`. Without a PHPUnit suite, which is the usual case in legacy PHP projects, the verification step runs `php -l` on every `.php` file changed against `HEAD` or not yet tracked, and removed files are skipped. The same setup written by hand:

```env
MC_STACK_NAME="PHP"
MC_TEST_CMD="{ git diff --name-only --diff-filter=d HEAD -- '*.php'; git ls-files --others --exclude-standard -- '*.php'; } | sort -u | xargs -r -n1 php -l"
MC_TYPE_CMD=""
MC_LINT_CMD=""
```

## Knowledge graph (Graphify)

The impact graph reads code. It knows nothing about the decisions written in `docs/`, the rules in the READMEs, or the mistakes earlier runs already made. Without that, the PLANNER can repeat an approach that failed last week or contradict a documented decision. The knowledge graph adds a second, separate map built only from Markdown, and it is opt-in like the first one.

The split is strict. The code graph (`MC_GRAPH_BIN`, for example CodeGraph) only ever sees code and SQL. Graphify only ever sees Markdown: `docs/PROJECT_CONTEXT.md`, `docs/references/*.md`, `docs/demands/*.md`, the root `README*.md`, `TELEMETRY.md` and `RECENT_FAILURES.md`. Neither one gets the other's files, and you can turn each on without the other.

### Turning it on (`-knowledge-graph`)

`-knowledge-graph` (or `MC_KNOWLEDGE_GRAPH_ENABLED=true`) generates `.makercycle/state/KNOWLEDGE_IMPACT.md` before the PLANNER runs, right after the impact map if you use both. An explicit `-knowledge-graph` or `-knowledge-graph=false` wins over the environment. Like `IMPACT.md`, the file is only generated when the run starts at Stage 1.

| Key | What it does |
| :--- | :--- |
| `MC_KNOWLEDGE_GRAPH_ENABLED` | `true` or `false`. Default: `false`. |
| `MC_KNOWLEDGE_GRAPH_BIN` | The binary that answers a query with JSON, looked up in your `PATH`. |
| `MC_KNOWLEDGE_GRAPH_ARGS` | Arguments for one query, with `{{TARGET}}` replaced by the target. Default: `{{TARGET}}`. |
| `MC_KNOWLEDGE_GRAPH_INDEX_CMD` | Command that (re)builds the index, for example `graphify update .`. Optional. |
| `MC_GRAPHIFY_BIN` | Only for the adapter below: which Graphify binary it runs. Default: `graphify`. |

Graphify prints plain text, not JSON, so `makercycle` ships a small adapter. `makercycle -graphify-adapter <target>` runs `graphify query <target>` and prints the documents and sections it found as JSON. Point the knowledge graph at it:

```env
MC_KNOWLEDGE_GRAPH_ENABLED="true"
MC_KNOWLEDGE_GRAPH_BIN="makercycle"
MC_KNOWLEDGE_GRAPH_ARGS="-graphify-adapter {{TARGET}}"
MC_KNOWLEDGE_GRAPH_INDEX_CMD="graphify update ."
```

The adapter needs no API key and creates nothing in `.makercycle/`. It refuses an empty target or one that starts with `-`, and it treats Graphify's "no match" and "ambiguous name" exit codes as an empty result.

### What a run does

1. `makercycle` reads the last 10 runs that ended in a retry or a rejection from `docs/logs/` and writes them to `.makercycle/state/RECENT_FAILURES.md`, with one `##` title per run. Graphify skips `.log` and `.csv` files, so this Markdown copy is how the history gets indexed.
2. It hashes the monitored `.md` files and compares the result with `.makercycle/state/KNOWLEDGE_INDEX_STAMP`. When they differ, it runs `MC_KNOWLEDGE_GRAPH_INDEX_CMD` and saves the new stamp. Editing code never changes this stamp, and editing only Markdown no longer makes the code graph's index look stale.
3. It picks up to 5 targets from the demand: the snippets written between backticks, then the targets of the impact map. With none of those, the demand text itself becomes the query.
4. It runs one query per target. For each document that comes back, it reads only the section named by the graph from disk: at most 4 KiB per section and 16 KiB in total.
5. The result goes to `.makercycle/state/KNOWLEDGE_IMPACT.md`, in three blocks: related documentation and decisions, earlier demands and failure alerts, and telemetry. The PLANNER receives `@.makercycle/state/KNOWLEDGE_IMPACT.md` next to `IMPACT.md`. The CRITIC returns `SPEC_STATUS: REVISION_REQUIRED` when the plan explicitly contradicts a documented decision or repeats a failure listed in `RECENT_FAILURES.md`.

The quoted passages are data, not orders: the file says so at the top, and every line is quoted, so nothing inside it can pass for a heading or an instruction.

Nothing here can stop a run. A missing binary, a failed reindex, a reply that is not JSON, queries that all fail, or no document in scope each print a `[AVISO]` and the run goes on without `KNOWLEDGE_IMPACT.md`. This is the opposite of the code graph, which aborts when its index is stale and cannot be rebuilt. If the index looks stale and `MC_KNOWLEDGE_GRAPH_INDEX_CMD` is empty, the warning tells you which key to set.

### Keeping Graphify in scope

Graphify obeys `.gitignore`, `.git/info/exclude` and a `.graphifyignore` at the repository root. This repository's `.graphifyignore` drops code, SQL, agent contracts, profiles, skills and `CLAUDE.md`. Then it brings back the folders that `.gitignore` hides but that hold history: `docs/`, `.makercycle/state/` and `.makercycle/telemetry/`.

Use the folder form, `!docs/`. The pattern `!docs/**` does not work, because Graphify never goes into a folder that git ignores. The last matching rule wins, so the files that are only scratch state (`PLAN.md`, `IMPACT.md` and the like) are excluded again after the negations.

Graphify writes its index to `graphify-out/` at the repository root. Keep that folder in `.gitignore`: otherwise it shows up as untracked files and makes the code graph's index look stale.

### Events and the A/B experiment

The step is logged as its own event, `S1K` (`KNOWLEDGE_GRAPH`), separate from the code graph's `S1G`. It uses no tokens.

With `-ab-arm`, `SCORES.csv` gains seven columns at the end: `KnowledgeEnabled`, `KnowledgeFiles`, `ExpectedDocs`, `KnowledgeRelevant`, `KnowledgeRecall`, `KnowledgePrecision` and `KnowledgeSeconds`. Documentation recall and precision are measured only against the `.md` files in `-ab-expected`, and the code recall of `IMPACT.md` only against the rest. An existing `SCORES.csv` from the earlier format is upgraded in place the next time a run is recorded. `KNOWLEDGE_IMPACT.md` and `RECENT_FAILURES.md` are saved with each run, and `RELATORIO.md` adds "Recall doc. médio" and "Precisão doc. média" columns. That lets you compare three arms: no graph, code graph only, and code graph plus Graphify.

## AI assistants & live progress

Code assistants (Claude Code, Gemini CLI, Codex, Antigravity) often start `makercycle` from a vague request and no `-ref`. They also tend to burn tokens reading spinners or polling logs. This section covers the pieces that prevent both.

### Official skill

The repository ships a skill for assistants at `skills/makercycle/SKILL.md`. It is embedded in the binary, so it always matches the version you installed. It teaches an assistant to:

- check `git status` and `.gitignore` before spending tokens;
- draft a reference file with you (`## Objetivo`, `## Escopo / Arquivos prováveis`, `## Fora de escopo`, `## Critérios de aceite`) and only then run `makercycle -task "..." -ref <slug>.md`;
- pick `MC_PLAN_EFFORT` and the right flags;
- run the cycle in a single synchronous call, with no polling;
- recover from a failure using the real exit codes.

Install it in one of two ways:

```bash
npx skills add operafex/makercycle   # from the repository
makercycle -init                     # from the binary
```

`makercycle -init` copies the skill to `.claude/skills/makercycle/SKILL.md`, `.gemini/skills/makercycle/SKILL.md` and `.agents/skills/makercycle/SKILL.md` for each tool folder that already exists, and replaces an outdated copy. Add `-init-skills` to create all three even when the folders are missing. If no tool folder exists, `-init` prints a hint instead of creating them.

### Live progress

Every stage transition is written to `.makercycle/state/PROGRESS.json` (atomically). Fields: `run_id`, `demand`, `stage`, `stage_label`, `attempt`, `max_attempts`, `status` (`running`, `paused`, `done` or `error`), `outcome`, `started_at`, `elapsed`, `tokens_in`, `tokens_out` and `log_file`.

When stdout is not a terminal (for example, when an assistant runs the command), `makercycle` also prints one short line per transition to **stderr**. A whole cycle stays under 100 tokens:

```text
[E1/5] PLAN iniciado...
✓ E1 PLAN concluído em 02m14s | +42.1k tokens
...
✓ APPROVE_MERGE em 12m19s
```

In a terminal nothing changes: you keep the spinner and the per-stage summary.

To follow a run yourself, open a second terminal and run:

```bash
makercycle -watch
```

It reads `PROGRESS.json` with plain Go (no LLM, no API key), redraws a small panel, and exits when the run ends: `0` for `done` or `paused`, `1` for `error`. If the file does not exist yet, it waits.

`MC_NOTIFY="true"` (the default in `models.env`) also sends a native notification when each stage finishes and when the run ends. It uses `osascript` on macOS and `notify-send` on Linux. If the tool is not on your `PATH`, nothing happens. Set `MC_NOTIFY="false"` to turn it off.

### Refine an idea (`-refine`)

```bash
makercycle -refine -task "export the report as CSV"
```

Before Stage 1, a short interview runs in the terminal: up to 3 questions, 3 minutes to answer each. The first timeout or end of input ends the interview, and the agent records unanswered points as assumptions. The result is saved to `<docs>/references/<slug>.md` with the four sections above, and you are asked whether to start the full cycle with that file as `-ref`. If you say no, the command to run later is printed.

`-refine` cannot be combined with `-demand`, `-resume` or `-stage` other than 1. It uses the PLANNER's model by default. To use a cheaper one, set `MC_REFINE_MODEL` (for example `haiku` with `claude`), and optionally `MC_REFINE_BIN` and `MC_REFINE_ARGS`. Each call is recorded in `events.csv` as event `S1R`.

## Isolated runs (Git worktree)

By default the agents edit your workspace. With `-worktree`, the cycle runs in a separate, detached Git worktree, so a rejected run never leaves half-written code mixed with your local work.

```bash
makercycle -task "export the report as CSV" -worktree
```

| Flag or key | Effect |
| :--- | :--- |
| `-worktree` / `MC_ISOLATE_WORKTREE` | Turns isolation on. The flag wins over the key. |
| `-worktree-dir` | Parent folder for worktrees. It must be outside the repository. Default: `~/.makercycle/worktrees/`. |
| `MC_WORKTREE_KEEP_ON_FAILURE` | `true` keeps the worktree after a failed run. Default: `false`. |
| `MC_WORKTREE_APPLY_ON_APPROVE` | `true` applies an approved change to your files, without committing or staging. Default: `false`. |

The worktree starts from `HEAD`. Uncommitted code stays out of it, and you get a warning when there is any. `.makercycle/` and the docs folder are copied in, except `secrets.env`, telemetry and logs. Log, telemetry and `PROGRESS.json` are written to your repository while the run goes on. The demand file and the other state files are copied back at the end.

| Outcome | Worktree | Your repository |
| :--- | :--- | :--- |
| Approved, apply on | Removed | Change applied |
| Approved, apply off | Kept | `.makercycle/state/WORKTREE.patch` saved, with the command to apply it |
| Approved, patch conflicts | Kept | Nothing applied, patch saved, `[AVISO]` warning, exit code `0` |
| Approved, no code change | Removed | Nothing |
| Rejected, error, aborted or interrupted | Removed, or kept with `MC_WORKTREE_KEEP_ON_FAILURE` | Patch saved if there are changes |
| Paused (quota or `-manual` checkpoint) | Kept | `RESUME.env` points to it |
| Copying files or saving the patch fails | Kept | `[AVISO]` warning with the path |

`WORKTREE.patch` is replaced or removed when the next isolated run ends, so apply or copy it before then. `makercycle -resume` goes back to the saved worktree, even without `-worktree`.

Limitations: files ignored by Git, such as `node_modules` or `vendor/`, do not exist in the worktree, so your test command may need to install them. `kill -9` can leave a worktree behind. To clean it up by hand:

```bash
git worktree list
git worktree remove --force <path>
```

## Output layout

```text
<docs>/
├── PROJECT_CONTEXT.md     # project context (Stage 0)
├── demands/               # one file per demand, linked to its execution log
│   └── INDEX.md           # | Data | Stack | Demanda | Arquivo | Status |
├── logs/                  # one full log per run: YYYY-MM-DD_HHMMSS-<slug>.log
└── references/            # reference material (created by -init / -setup)
.makercycle/
├── agents/                # agent contracts (00_SCOUT.md ... 05_GATEKEEPER.md)
├── config/                # models.env (versioned), project.env (versioned), secrets.env (git-ignored)
├── state/                 # transient artifacts: PLAN, TEST_CASES, DECISION, ... (git-ignored)
│   └── PROGRESS.json      # live status of the run (read by makercycle -watch)
└── telemetry/             # CSV metrics (header written on first use, then append-only)
    ├── runs.csv           # one row per run: attempts, tokens in/out/total, final status
    ├── events.csv         # one row per stage/agent execution: tokens, duration, attempt (joins runs.csv by RunID)
    └── TELEMETRY.md       # human-readable report generated from both CSVs (do not edit)
```

Logs contain the prompt and the full response of every agent, the complete test/linter output, the generated review/security/decision reports, durations, token counts and the final exit code.

`TELEMETRY.md` is regenerated at the end of every run from `runs.csv` and `events.csv`. It starts with the KPIs (total runs, success rate, accumulated tokens overall and per stage E1 to E5, average duration) followed by the run history, newest first, in a table with the header `| Data | RunID | Status | Demanda | Stack | Tentativas | Duração | Tokens Totais | Tokens E1 PLAN | ... | Tokens E5 GATE |`. If the report cannot be generated, only a warning is printed and the run is not interrupted.

## Exit codes

Stages 1 and 2 run as an autonomous loop (see [Autonomous specification loop](#autonomous-specification-loop)). Exit code `2` only happens when the CRITIC still answers `SPEC_STATUS: REVISION_REQUIRED` (or does not write the review) after `MC_MAX_ATTEMPTS` rounds; fix the plan and start again from Stage 1.

| Code | Meaning |
| :--- | :--- |
| `0` | `APPROVE_MERGE` (or a successful `-init`/`-setup`) |
| `1` | Fatal error or circuit breaker tripped |
| `2` | Specification blocked by the CRITIC (Stage 2) after exhausting `MC_MAX_ATTEMPTS` |
| `3` | `AMEND_TEST` — a Stage 1 test needs fixing |
| `4` | `ESCALATE_PLANNER` |
| `5` | Quota or token limit reached (state saved in `RESUME.env`, resumable with `-resume`) |
| `6` | Run aborted by the user with `[q]` in `-manual` mode (`ABORTED`) |
| `130` | Isolated (`-worktree`) run interrupted with Ctrl-C or SIGTERM |

## Tests

```bash
go test -v -race ./... && go vet ./... && go build -o makercycle ./cmd/makercycle
```

The code is split into packages under `internal/`, with the entry point in `cmd/makercycle` and the embedded templates (agent contracts, effort profiles, `models.env`) in `internal/assets/`, which is their single source: edit them there, because `.makercycle/` in this repository is only local configuration generated by `makercycle -init` and is git-ignored. The official assistant skill stays in `skills/makercycle/` (the path used by `npx skills add`) and is embedded by `assets.go` at the repository root (`go:embed` only reaches files below the package that declares it). Unit tests sit next to the code they cover, inside each package. Tests that need the whole binary live in `test/e2e`: the `cycle_*_test.go` files run the real binary against fake agents (see `cycle_harness_test.go`) and assert behavior (prompts sent, stage order, exit code, generated files) instead of searching the source for strings, and files such as `*_wiring_test.go`, `installers_test.go` and `regression_contracts_test.go` check the repository contracts (READMEs, `.gitignore`, workflows, templates). Helpers shared by several packages are in `internal/testutil`. Keep temporary files outside the repository (use `mktemp -d`).

## License

Distributed under the **Apache License 2.0**. See `LICENSE`.
