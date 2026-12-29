# Comparing alternatives

[Back to the README](../../../README.md)

Use this when you can think of two or more ways to build the same thing and want to see them working before you pick one. `makercycle` runs a full cycle for each alternative, puts the results in a decision matrix and, unless you say otherwise, implements the winner with a new cycle in your workspace.

It costs roughly one cycle per alternative, plus the comparison and the final cycle. The estimate is printed before anything is spent.

It needs a Git repository with at least one commit. Uncommitted changes are left out of the alternatives, which all start from `HEAD`.

## Declaring the alternatives

On the command line, with `-alt "<label>: <description>"` once per alternative (it implies `-compare`):

```bash
makercycle -task "Add a cache to the catalog" -compare \
  -alt "A: Redis with a 5 minute TTL" \
  -alt "B: in-process LRU"
```

Or in a reference or demand file, under `## Alternativas` (`## Alternatives` and `## Options` also work):

```markdown
## Alternativas

### A: Redis
Shared between instances, 5 minute TTL.

### B: In-process LRU
No new service to operate.

## Objetivo da comparação
Which option is cheaper to run without losing latency?

## Simulações
- smoke: go test ./internal/cache -run Smoke
- latency: ./scripts/bench.sh (melhor: menor)

## Critérios de decisão
- correcao: 40
- seguranca: 30
- custo: 30
```

In automatic detection, labels start at `A` (or `1`) and are consecutive. With `-alt` you can use your own labels (up to 16 characters). You need at least two, and at most four by default (`MC_COMPARE_MAX_ALTERNATIVES`). The `-task` text can carry them inline too: `"cache: Alternativa A: Redis; Alternativa B: LRU"`. `-alt` wins over the files.

With `-compare` and no alternatives anywhere, a terminal asks you for them, one per line. Without a terminal it stops with an error.

### Automatic detection

A normal `-task` whose text or reference declares alternatives stops to ask before calling any agent: compare them, implement only one, ignore the list, or quit. Without a terminal it stops with an error that tells you to pass `-compare` (add `-yes` to skip the questions) or `-no-compare`. `-no-compare` (or `MC_COMPARE_DETECT="false"`) runs the demand as it is.

## What happens

1. **Weights.** Explicit criteria are used as they are. Otherwise, if there is a goal (`-goal`, the `## Objetivo da comparação` section, or the project overview), the COMPARATOR derives the weights from it and you can accept or edit them. With no goal, the default table applies.
2. **One cycle per alternative**, one after the other, each in its own worktree. Each one only receives its own description.
3. **Checks.** The approved alternatives run your test, type and lint commands, then the simulations.
4. **Diagnosis.** The COMPARATOR scores what needs judgment and writes a verdict. The totals and the ranking are computed by the program.
5. **Decision and final cycle.**

## The matrix

Each criterion scores from 0 to 5 and the total goes up to 100.

| Criterion | Default weight | Where the score comes from |
| :--- | :--- | :--- |
| `correcao` | 30 | Stage 4 result, final tests and attempts used |
| `seguranca` | 15 | AUDITOR findings, by severity |
| `escopo` | 15 | Files changed outside the plan; a forbidden path scores zero |
| `custo` | 10 | Tokens, time and attempts, relative to the other alternatives |
| `manutenibilidade` | 20 | COMPARATOR |
| `risco` | 10 | COMPARATOR |
| `simulacoes` | 15 | Only when there are simulations; the other weights shrink to make room |

A rejected alternative stays in the report with its reason, without a score.

If the first two are less than `MC_COMPARE_MIN_MARGIN` points apart (5 by default), it is a technical tie. In automatic mode it is broken by the heaviest criterion, then correctness, then fewer tokens. In `-manual` mode you are told and you choose.

To fix the weights yourself, use the `## Critérios de decisão` section or `MC_COMPARE_CRITERIA="correcao=40,seguranca=30,custo=30"`. A criterion you leave out keeps its default weight, and the sum is rescaled to 100.

## Simulations

A simulation is a command that exercises the finished alternative. Declare it with `-sim "<name>: <command>"` or under `## Simulações`. It runs in the alternative's worktree through `sh -c`, with API keys and the variables from `secrets.env` removed from its environment.

Lines printed as `METRIC <name>=<number>` are collected. Add `(melhor: menor)` or `(melhor: maior)` (lower or higher is better) to make the metric count in the score.

```bash
makercycle -task "cache" -compare -ref cache.md -sim "latency: ./scripts/bench.sh (melhor: menor)"
```

Each command has a time limit of `MC_COMPARE_SIM_TIMEOUT` (10 minutes), which also applies to the final tests.

> Simulations run with your user's permissions. Before anything is spent, `makercycle` lists the name, command and source of each one. If they come from a file (reference or demand, including one written by `-refine`), it asks for confirmation, even with `-yes`, and the default is no. Without an interactive terminal, only the ones declared with `-sim` are accepted. Sections inside HTML comments are ignored.

## Deciding

The automatic mode implements the recommendation right away. Other options:

- `-manual` shows the summary and asks: take the recommendation, pick a different alternative, take the proposed combination, redo the comparison with your feedback, decide later, or quit.
- `-compare-only` (or `MC_COMPARE_FINAL="false"`) stops at the report. The status is `awaiting_decision`.

Decide later with:

```bash
makercycle -decide B
makercycle -decide A+B                        # only if the combination was the verdict
makercycle -decide A -compare-id 2026-12-28-cache
```

Choosing a rejected alternative needs `-yes`.

A combination is only proposed when every part of it cites evidence. `MC_COMPARE_ALLOW_COMBINATION="false"` turns it off.

The final cycle is a normal cycle in your workspace, with the chosen description, the summary and the plan of the chosen alternative as references.

## Interruptions

- **Quota** (exit code `5`): `makercycle -resume` continues from the alternative that stopped. The finished ones are not run again.
- **Pending decision**: `makercycle -resume` shows the summary again. `makercycle -resume -manual=false` implements the recommendation.
- **Ctrl-C**: the comparison ends, the worktree in use is removed, and it cannot be resumed.

## Output

```text
<docs>/comparisons/2026-12-28-<slug>/
├── RESUMO.md       # one page: recommendation and why
├── MATRIZ.md       # scores and weights
├── MATRIZ.csv      # the same, for a spreadsheet
├── RELATORIO.md    # everything, including the COMPARATOR diagnosis
└── A/  B/  ...     # alt.patch, plan, reports, cycle log and check logs of each one
```

The folder is added to `.gitignore` by `-init`. Values of API keys and of `secrets.env` variables are redacted from what is written there, but the patches and logs are your code, so read them before sharing.

## Exit codes

| Code | Meaning |
| :--- | :--- |
| `0` | Final cycle approved, or comparison finished with the decision pending |
| `5` | Quota reached; continue with `-resume` |
| `6` | Aborted at a prompt |
| `8` | No alternative was approved |
| `130` | Interrupted |

The final cycle returns its own code, the same as any cycle.
