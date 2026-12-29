# Referência

[Voltar ao README](../../../README.pt-BR.md)

## Estrutura gerada

```text
<docs>/
├── PROJECT_CONTEXT.md     # contexto do projeto (Etapa 0)
├── demands/               # um arquivo por demanda, ligado ao log da execução
│   └── INDEX.md           # | Data | Stack | Demanda | Arquivo | Status |
├── logs/                  # um log completo por execução: AAAA-MM-DD_HHMMSS-<slug>.log
├── references/            # material de referência (criada por -init / -setup)
└── comparisons/           # uma pasta por -compare: resumo, matriz, relatório e cada alternativa (ignorada pelo git)
.makercycle/
├── agents/                # contratos dos agentes (00_SCOUT.md ... 05_GATEKEEPER.md, 06_COMPARATOR.md)
├── config/                # models.env (versionado), project.env (versionado), secrets.env (ignorado pelo git)
├── state/                 # artefatos transitórios: PLAN, TEST_CASES, DECISION, ... (ignorado)
│   ├── COMPARE.json       # estado da comparação em curso (usado por -resume e -decide)
│   └── PROGRESS.json      # estado em tempo real da execução (lido por makercycle -watch)
└── telemetry/             # métricas em CSV (cabeçalho criado no primeiro uso, depois só append)
    ├── runs.csv           # uma linha por execução: tentativas, tokens in/out/total, status final
    ├── events.csv         # uma linha por etapa/agente: tokens, duração, tentativa (junta com runs.csv via RunID)
    └── TELEMETRY.md       # relatório legível gerado a partir dos dois CSVs (não edite)
```

Os logs trazem o prompt e a resposta completa de cada agente, a saída integral de testes/linters, os relatórios de revisão/segurança/decisão, durações, contagem de tokens e o código de saída final.

O `TELEMETRY.md` é regenerado ao final de cada execução a partir de `runs.csv` e `events.csv`. Ele começa pelos KPIs (total de execuções, taxa de sucesso, tokens acumulados no geral e por etapa E1 a E5, duração média) e segue com o histórico das execuções, da mais recente para a mais antiga, em uma tabela com o cabeçalho `| Data | RunID | Status | Demanda | Stack | Tentativas | Duração | Tokens Totais | Tokens E1 PLAN | ... | Tokens E5 GATE |`. Se o relatório não puder ser gerado, apenas um aviso é exibido e a execução não é interrompida.

## Flags do setup

| Flag | Usar com | Efeito |
| :--- | :--- | :--- |
| `-yes` / `-y` | `-setup`, `-init`, `-compare`, `-compare-only`, `-alt`, `-decide` | Aceita todas as propostas sem perguntar. Nunca exporta chaves de API. |
| `-stack <preset>` | `-setup`, `-init` | Define a stack: `go`, `node-api`, `node-front`, `python`, `rust`. |
| `-db <banco>` | `-setup`, `-init` | Define o banco: `postgres`, `sqlite`, `mysql`, `mongodb`, `none`. |
| `-save-global-keys` | sozinha ou com `-save-global` | Mescla as chaves de API do projeto na sua home. `-force` sobrescreve conflitos. |

## Flags da comparação

| Flag | Efeito |
| :--- | :--- |
| `-compare` | Roda um ciclo por alternativa e compara |
| `-alt "<rótulo>: <texto>"` | Declara uma alternativa (repetível) |
| `-compare-only` | Para no relatório |
| `-decide <rótulo>` | Implementa uma comparação pendente (`-compare-id` escolhe qual) |
| `-no-compare` | Ignora as alternativas detectadas |
| `-sim "<nome>: <comando>"` | Simulação rodada em cada alternativa aprovada (repetível) |
| `-goal "<texto>"` | Objetivo usado para derivar os pesos |

Detalhes em [Comparar alternativas](05-compare-alternatives.md). O `runs.csv` também ganha `CompareID`, `Alternative` e `CompareRole` no fim, e o `TELEMETRY.md` ganha a seção `Comparações`.

## Códigos de saída

As Etapas 1 e 2 rodam como um loop autônomo (veja [Loop autônomo de especificação](../../../README.pt-BR.md#loop-autônomo-de-especificação)). O código `2` só ocorre quando o CRITIC ainda responde `SPEC_STATUS: REVISION_REQUIRED` (ou não grava o parecer) após `MC_MAX_ATTEMPTS` rodadas; corrija o plano e recomece pela Etapa 1.

| Código | Significado |
| :--- | :--- |
| `0` | `APPROVE_MERGE` (ou `-init`/`-setup` bem-sucedido) |
| `1` | Erro fatal ou circuit breaker acionado |
| `2` | Especificação bloqueada pelo CRITIC (Etapa 2) após esgotar `MC_MAX_ATTEMPTS` |
| `3` | `AMEND_TEST` — teste da Etapa 1 precisa de correção |
| `4` | `ESCALATE_PLANNER` |
| `5` | Limite de cota ou tokens atingido (estado gravado em `RESUME.env`, retomável com `-resume`) |
| `6` | Execução abortada pelo usuário com `[q]` no modo `-manual` (`ABORTED`) |
| `8` | Nenhuma alternativa de uma comparação foi aprovada |
| `130` | Execução isolada (`-worktree`) interrompida por Ctrl-C ou SIGTERM |
