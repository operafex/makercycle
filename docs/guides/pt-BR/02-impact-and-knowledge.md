# Grafo de impacto e grafo de conhecimento

[Voltar ao README](../../../README.pt-BR.md)

## Grafo de impacto e proteção de legado

Repositórios grandes ou legados são o ponto fraco do PLANNER: ele mapeia o impacto de memória, e o CRITIC só audita o que o plano declarou. Esta seção traz três recursos opcionais: um mapa de impacto gerado por uma CLI de grafo de código externa, uma lista de caminhos que nenhuma etapa pode tocar e um modo A/B para medir se o grafo compensa. Sem nenhum deles configurado, prompts e banners ficam idênticos aos de antes.

O jeito mais fácil de ligar qualquer um dos grafos é o `makercycle -setup`: ele propõe os dois, instala o que faltar e grava as chaves abaixo. A configuração manual deste guia serve para outras ferramentas ou ajustes finos.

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
