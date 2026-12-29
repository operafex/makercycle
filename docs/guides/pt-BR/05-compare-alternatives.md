# Comparar alternativas

[Voltar ao README](../../../README.pt-BR.md)

Use quando houver dois ou mais jeitos de construir a mesma coisa e você quiser vê-los funcionando antes de escolher. O `makercycle` roda um ciclo completo para cada alternativa, junta os resultados numa matriz de decisão e, se você não disser o contrário, implementa a vencedora com um ciclo novo no seu workspace.

Custa mais ou menos um ciclo por alternativa, mais a comparação e o ciclo final. A estimativa aparece antes de qualquer gasto.

É preciso um repositório git com pelo menos um commit. Alterações não commitadas ficam fora das alternativas, que partem todas do `HEAD`.

## Como declarar as alternativas

Na linha de comando, com `-alt "<rótulo>: <descrição>"` uma vez para cada uma (já implica `-compare`):

```bash
makercycle -task "Adicionar cache ao catálogo" -compare \
  -alt "A: Redis com TTL de 5 minutos" \
  -alt "B: LRU em memória"
```

Ou num arquivo de referência ou de demanda, na seção `## Alternativas` (`## Opções` e `## Abordagens` também valem):

```markdown
## Alternativas

### A: Redis
Compartilhado entre instâncias, TTL de 5 minutos.

### B: LRU em memória
Sem serviço novo para operar.

## Objetivo da comparação
Qual opção é mais barata de manter sem perder latência?

## Simulações
- fumaca: go test ./internal/cache -run Smoke
- latencia: ./scripts/bench.sh (melhor: menor)

## Critérios de decisão
- correcao: 40
- seguranca: 30
- custo: 30
```

Na detecção automática, os rótulos começam em `A` (ou `1`) e são consecutivos. Com `-alt`, você pode usar rótulos próprios (até 16 caracteres). São no mínimo duas e, por padrão, no máximo quatro (`MC_COMPARE_MAX_ALTERNATIVES`). O texto do `-task` também pode trazê-las: `"cache: Alternativa A: Redis; Alternativa B: LRU"`. O `-alt` vence os arquivos.

Com `-compare` e nenhuma alternativa declarada, o terminal pede uma por linha. Sem terminal, o comando para com erro.

### Detecção automática

Um `-task` comum cujo texto ou referência declara alternativas pergunta antes de chamar qualquer agente: comparar, implementar só uma, ignorar a lista ou sair. Sem terminal, ele para com um erro que manda usar `-compare` (com `-yes` para não perguntar) ou `-no-compare`. O `-no-compare` (ou `MC_COMPARE_DETECT="false"`) roda a demanda como está.

## O que acontece

1. **Pesos.** Critérios explícitos valem como estão. Sem eles, se houver objetivo (`-goal`, a seção `## Objetivo da comparação` ou a visão geral do projeto), o COMPARATOR deriva os pesos e você pode aceitar ou editar. Sem objetivo, vale a tabela padrão.
2. **Um ciclo por alternativa**, um depois do outro, cada um no seu worktree. Cada um recebe só a própria descrição.
3. **Verificações.** As aprovadas rodam seus comandos de teste, tipos e lint, e depois as simulações.
4. **Diagnóstico.** O COMPARATOR dá nota ao que exige julgamento e escreve um veredito. Os totais e o ranking são calculados pelo programa.
5. **Decisão e ciclo final.**

## A matriz

Cada critério vale de 0 a 5 e o total vai até 100.

| Critério | Peso padrão | De onde sai a nota |
| :--- | :--- | :--- |
| `correcao` | 30 | Resultado da Etapa 4, testes finais e tentativas usadas |
| `seguranca` | 15 | Achados do AUDITOR, por severidade |
| `escopo` | 15 | Arquivos alterados fora do plano; caminho proibido zera |
| `custo` | 10 | Tokens, tempo e tentativas em relação às outras |
| `manutenibilidade` | 20 | COMPARATOR |
| `risco` | 10 | COMPARATOR |
| `simulacoes` | 15 | Só quando há simulações; os outros pesos encolhem para abrir espaço |

A alternativa reprovada continua no relatório com o motivo, sem nota.

Se as duas primeiras ficam a menos de `MC_COMPARE_MIN_MARGIN` pontos (5 por padrão), é empate técnico. No automático ele é desfeito pelo critério de maior peso, depois pela correção e depois por menos tokens. No `-manual` você é avisado e escolhe.

Para fixar os pesos, use a seção `## Critérios de decisão` ou `MC_COMPARE_CRITERIA="correcao=40,seguranca=30,custo=30"`. O critério que você não citar mantém o peso padrão, e a soma volta a 100.

## Simulações

Simulação é um comando que exercita a alternativa pronta. Declare com `-sim "<nome>: <comando>"` ou em `## Simulações`. Ela roda no worktree da alternativa, por `sh -c`, sem as chaves de API e sem as variáveis do `secrets.env` no ambiente.

Linhas impressas no formato `METRIC <nome>=<número>` são coletadas. Acrescente `(melhor: menor)` ou `(melhor: maior)` para a métrica contar na nota.

```bash
makercycle -task "cache" -compare -ref cache.md -sim "latencia: ./scripts/bench.sh (melhor: menor)"
```

Cada comando tem o limite de `MC_COMPARE_SIM_TIMEOUT` (10 minutos), que também vale para os testes finais.

> As simulações rodam com as permissões do seu usuário. Antes de gastar qualquer coisa, o `makercycle` lista o nome, o comando e a origem de cada uma. Se vierem de um arquivo (referência ou demanda, inclusive a escrita pelo `-refine`), ele pede confirmação, mesmo com `-yes`, e o padrão é não. Sem terminal interativo, só valem as declaradas com `-sim`. Seções dentro de comentários HTML são ignoradas.

## Como decidir

O modo automático já implementa a recomendação. As outras opções:

- `-manual` mostra o resumo e pergunta: seguir a recomendação, escolher outra, seguir a combinação proposta, refazer a comparação com o seu comentário, decidir depois ou sair.
- `-compare-only` (ou `MC_COMPARE_FINAL="false"`) para no relatório. O estado fica `awaiting_decision`.

Para decidir depois:

```bash
makercycle -decide B
makercycle -decide A+B                        # só se a combinação foi o veredito
makercycle -decide A -compare-id 2026-12-28-cache
```

Escolher uma alternativa reprovada exige `-yes`.

A combinação só é proposta quando cada parte dela cita evidência. `MC_COMPARE_ALLOW_COMBINATION="false"` desliga.

O ciclo final é um ciclo comum no seu workspace, com a descrição escolhida, o resumo e o plano da escolhida como referências.

## Interrupções

- **Cota** (código `5`): `makercycle -resume` continua da alternativa que parou. As prontas não rodam de novo.
- **Decisão pendente**: `makercycle -resume` mostra o resumo outra vez. `makercycle -resume -manual=false` implementa a recomendação.
- **Ctrl-C**: a comparação termina, o worktree em uso é removido e não há retomada.

## Saída

```text
<docs>/comparisons/2026-12-28-<slug>/
├── RESUMO.md       # uma página: a recomendação e o porquê
├── MATRIZ.md       # notas e pesos
├── MATRIZ.csv      # o mesmo, para planilha
├── RELATORIO.md    # tudo, com o diagnóstico do COMPARATOR
└── A/  B/  ...     # alt.patch, plano, relatórios, log do ciclo e logs das verificações de cada uma
```

O `-init` põe a pasta no `.gitignore`. Valores de chaves de API e das variáveis do `secrets.env` são ocultados no que é gravado ali, mas os patches e logs são o seu código: leia antes de compartilhar.

## Códigos de saída

| Código | Significado |
| :--- | :--- |
| `0` | Ciclo final aprovado, ou comparação concluída com a decisão pendente |
| `5` | Cota atingida; continue com `-resume` |
| `6` | Abortada numa pergunta |
| `8` | Nenhuma alternativa foi aprovada |
| `130` | Interrompida |

O ciclo final devolve o próprio código, como qualquer ciclo.
