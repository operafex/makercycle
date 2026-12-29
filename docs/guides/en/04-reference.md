# Reference

[Back to the README](../../../README.md)

## Output layout

```text
<docs>/
├── PROJECT_CONTEXT.md     # project context (Stage 0)
├── demands/               # one file per demand, linked to its execution log
│   └── INDEX.md           # | Data | Stack | Demanda | Arquivo | Status |
├── logs/                  # one full log per run: YYYY-MM-DD_HHMMSS-<slug>.log
├── references/            # reference material (created by -init / -setup)
└── comparisons/           # one folder per -compare run: summary, matrix, report and each alternative (git-ignored)
.makercycle/
├── agents/                # agent contracts (00_SCOUT.md ... 05_GATEKEEPER.md, 06_COMPARATOR.md)
├── config/                # models.env (versioned), project.env (versioned), secrets.env (git-ignored)
├── state/                 # transient artifacts: PLAN, TEST_CASES, DECISION, ... (git-ignored)
│   ├── COMPARE.json       # state of the current comparison (used by -resume and -decide)
│   └── PROGRESS.json      # live status of the run (read by makercycle -watch)
└── telemetry/             # CSV metrics (header written on first use, then append-only)
    ├── runs.csv           # one row per run: attempts, tokens in/out/total, final status
    ├── events.csv         # one row per stage/agent execution: tokens, duration, attempt (joins runs.csv by RunID)
    └── TELEMETRY.md       # human-readable report generated from both CSVs (do not edit)
```

Logs contain the prompt and the full response of every agent, the complete test/linter output, the generated review/security/decision reports, durations, token counts and the final exit code.

`TELEMETRY.md` is regenerated at the end of every run from `runs.csv` and `events.csv`. It starts with the KPIs (total runs, success rate, accumulated tokens overall and per stage E1 to E5, average duration) followed by the run history, newest first, in a table with the header `| Data | RunID | Status | Demanda | Stack | Tentativas | Duração | Tokens Totais | Tokens E1 PLAN | ... | Tokens E5 GATE |`. If the report cannot be generated, only a warning is printed and the run is not interrupted.

## Setup flags

| Flag | Use with | Effect |
| :--- | :--- | :--- |
| `-yes` / `-y` | `-setup`, `-init`, `-compare`, `-compare-only`, `-alt`, `-decide` | Accepts every proposal without asking. Never exports API keys. |
| `-stack <preset>` | `-setup`, `-init` | Sets the stack: `go`, `node-api`, `node-front`, `python`, `rust`. |
| `-db <database>` | `-setup`, `-init` | Sets the database: `postgres`, `sqlite`, `mysql`, `mongodb`, `none`. |
| `-save-global-keys` | on its own or with `-save-global` | Merges the project API keys into your home. `-force` overwrites conflicts. |

## Comparison flags

| Flag | Effect |
| :--- | :--- |
| `-compare` | Runs one cycle per alternative and compares them |
| `-alt "<label>: <text>"` | Declares an alternative (repeatable) |
| `-compare-only` | Stops at the report |
| `-decide <label>` | Implements a pending comparison (`-compare-id` picks which one) |
| `-no-compare` | Ignores detected alternatives |
| `-sim "<name>: <command>"` | Simulation run in each approved alternative (repeatable) |
| `-goal "<text>"` | Goal used to derive the weights |

Details in [Comparing alternatives](05-compare-alternatives.md). `runs.csv` also has `CompareID`, `Alternative` and `CompareRole` at the end, and `TELEMETRY.md` gets a `Comparações` section.

## Exit codes

Stages 1 and 2 run as an autonomous loop (see [Autonomous specification loop](../../../README.md#autonomous-specification-loop)). Exit code `2` only happens when the CRITIC still answers `SPEC_STATUS: REVISION_REQUIRED` (or does not write the review) after `MC_MAX_ATTEMPTS` rounds; fix the plan and start again from Stage 1.

| Code | Meaning |
| :--- | :--- |
| `0` | `APPROVE_MERGE` (or a successful `-init`/`-setup`) |
| `1` | Fatal error or circuit breaker tripped |
| `2` | Specification blocked by the CRITIC (Stage 2) after exhausting `MC_MAX_ATTEMPTS` |
| `3` | `AMEND_TEST` — a Stage 1 test needs fixing |
| `4` | `ESCALATE_PLANNER` |
| `5` | Quota or token limit reached (state saved in `RESUME.env`, resumable with `-resume`) |
| `6` | Run aborted by the user with `[q]` in `-manual` mode (`ABORTED`) |
| `8` | No alternative of a comparison was approved |
| `130` | Isolated (`-worktree`) run interrupted with Ctrl-C or SIGTERM |
