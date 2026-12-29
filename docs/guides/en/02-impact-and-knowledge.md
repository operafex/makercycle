# Impact graph and knowledge graph

[Back to the README](../../../README.md)

## Impact graph & legacy protection

Big or legacy repositories hurt the PLANNER most: it maps the blast radius from memory, and the CRITIC only audits what the plan declared. This section adds three opt-in tools: an impact map built by an external code-graph CLI, a list of paths no stage may touch, and an A/B mode to measure whether the graph pays off. With none of them configured, prompts and banners are identical to before.

The easiest way to turn either graph on is `makercycle -setup`: it proposes both, installs what is missing and writes the keys below. The manual configuration in this guide is for other tools or fine tuning.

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
