# Configuration

[Back to the README](../../../README.md)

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

### Global keys

To configure a key once and reuse it, send the project keys to your home:

```bash
makercycle -save-global-keys
```

It reads `.makercycle/config/secrets.env` and merges only `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY` and `MC_API_KEY` into `~/.makercycle/config/secrets.env` (folder `0700`, file `0600`). Keys that exist only in your home are kept. When a key has a different value on each side, the home one wins and the summary lists it as a conflict; `-force` replaces it. Comments and other variables in the project file are not copied. If the destination is a symbolic link, the command refuses to write. Keys still in `project.env` are not exported: move them to `secrets.env` first. `-setup` and `-init` ask about this at the end, with "no" as the default.

## Execution options

`-setup` and `-init` propose these options and save what you accept in `.makercycle/config/project.env`. Each one is independent: there are no levels or profiles. Precedence is flag > variable exported in the OS > file > off. `models.env` also wins over `project.env`, so don't set these keys there.

| Option | Project key | Task flag |
| :--- | :--- | :--- |
| Run each cycle in a worktree | `MC_ISOLATE_WORKTREE` | `-worktree` / `-worktree=false` |
| Map the impact on the code (CodeGraph) | `MC_GRAPH_ENABLED` | `-graph` / `-graph=false` |
| Map docs and history (Graphify) | `MC_KNOWLEDGE_GRAPH_ENABLED` | `-knowledge-graph` / `-knowledge-graph=false` |
| Apply the approved change to your files (worktree only) | `MC_WORKTREE_APPLY_ON_APPROVE` | key only |
| Paths the cycle may never change | `MC_FORBIDDEN_PATHS` | key only |

What each costs: the worktree does not have ignored files such as `node_modules`, so tests may need to install them. The two graphs add context to the prompts, which means more tokens per demand. A task flag such as `-graph=false` turns off what the file turns on, without changing the file.

### What "large" means

The proposal treats a project as large when any of these is true: more than 200 code files, more than 20,000 lines, or 3 or more files with more than 1,000 lines. The scan skips hidden folders, `node_modules`, `vendor`, `dist`, `build`, `coverage`, `target`, minified files and files over 2 MB, and stops after about 2 seconds or 20,000 files (numbers then show `+`). The limits are constants in `internal/setupflow/project_metrics.go`.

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

## Comparing alternatives

These keys configure [`-compare`](05-compare-alternatives.md). Set them in `.makercycle/config/models.env` or export them for one run.

The COMPARATOR derives the weights and judges the alternatives. Empty keys inherit the GATEKEEPER (without its skill). A different provider from the MAKER is recommended. If `MC_COMPARATOR_BIN` points to a different CLI, the GATEKEEPER model and arguments are not inherited.

| Key | Purpose |
| :--- | :--- |
| `MC_COMPARATOR_BIN` | CLI of the COMPARATOR |
| `MC_COMPARATOR_MODEL` | Model name passed to the CLI (`--model`) |
| `MC_COMPARATOR_ARGS` | Extra CLI arguments |
| `MC_COMPARATOR_SKILL` | Skill added to the COMPARATOR prompt |

| Key | Default | Purpose |
| :--- | :--- | :--- |
| `MC_COMPARE_MAX_ALTERNATIVES` | `4` | Maximum number of alternatives |
| `MC_COMPARE_MIN_MARGIN` | `5` | Below this difference, in points, it is a technical tie |
| `MC_COMPARE_CRITERIA` | empty | Fixed weights, such as `correcao=40,seguranca=30,custo=30` |
| `MC_COMPARE_FINAL` | `true` | `false` stops at the report |
| `MC_COMPARE_DETECT` | `true` | `false` turns off the detection of alternatives |
| `MC_COMPARE_MAX_SIMULATIONS` | `5` | Maximum number of simulations |
| `MC_COMPARE_SIM_TIMEOUT` | `10m` | Time limit of each simulation and final check |
| `MC_COMPARE_ALLOW_COMBINATION` | `true` | `false` rules out combination verdicts |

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
