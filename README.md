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

Edit `.makercycle/config/models.env` or override with environment variables (see full details in the [Model Customization](docs/guides/en/01-configuration.md#model-customization) section):

```bash
MC_MAKER_MODEL="GPT-OSS 120B (Medium)" makercycle -task "Add cursor pagination"
```

Each agent has `MC_<AGENT>_BIN`, `_MODEL` and `_ARGS` (extra CLI flags, e.g. permission flags needed for headless mode). `--dangerously-skip-permissions` disables permission prompts: use it only in trusted repositories.

## Documentation

The detailed guides live in [`docs/guides/en/`](docs/guides/en/):

- [Configuration](docs/guides/en/01-configuration.md): Models per stage, authentication, secrets, cross-auditing and planning effort.
- [Impact graph and knowledge graph](docs/guides/en/02-impact-and-knowledge.md): Impact map, forbidden paths, A/B experiment and Graphify.
- [AI assistants and isolated runs](docs/guides/en/03-assistants-and-worktree.md): Official skill, live progress, `-refine` and `-worktree`.
- [Reference](docs/guides/en/04-reference.md): Generated files and exit codes.

## Tests

```bash
go test -v -race ./... && go vet ./... && go build -o makercycle ./cmd/makercycle
```

The code is split into packages under `internal/`, with the entry point in `cmd/makercycle` and the embedded templates (agent contracts, effort profiles, `models.env`) in `internal/assets/`, which is their single source: edit them there, because `.makercycle/` in this repository is only local configuration generated by `makercycle -init` and is git-ignored. The official assistant skill stays in `skills/makercycle/` (the path used by `npx skills add`) and is embedded by `assets.go` at the repository root (`go:embed` only reaches files below the package that declares it). Unit tests sit next to the code they cover, inside each package. Tests that need the whole binary live in `test/e2e`: the `cycle_*_test.go` files run the real binary against fake agents (see `cycle_harness_test.go`) and assert behavior (prompts sent, stage order, exit code, generated files) instead of searching the source for strings, and files such as `*_wiring_test.go`, `installers_test.go` and `regression_contracts_test.go` check the repository contracts (READMEs, `.gitignore`, workflows, templates). Helpers shared by several packages are in `internal/testutil`. Keep temporary files outside the repository (use `mktemp -d`).

## License

Distributed under the **Apache License 2.0**. See `LICENSE`.
