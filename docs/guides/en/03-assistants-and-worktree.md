# AI assistants and isolated runs

[Back to the README](../../../README.md)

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

`makercycle -setup` proposes the worktree for large projects with a Git commit, together with `MC_WORKTREE_APPLY_ON_APPROVE=true`. If applying the approved change conflicts with your local edits, nothing is changed: the patch stays in `.makercycle/state/WORKTREE.patch` and the message shows the `git apply` command.

`-resume` also keeps the `-graph` and `-knowledge-graph` choices of the paused run, unless you pass the flag again.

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
