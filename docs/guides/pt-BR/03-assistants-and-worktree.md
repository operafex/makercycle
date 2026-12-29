# Assistentes de IA e execução isolada

[Voltar ao README](../../../README.pt-BR.md)

## Assistentes de IA e progresso em tempo real

Assistentes de código (Claude Code, Gemini CLI, Codex, Antigravity) costumam chamar o `makercycle` com um pedido vago e sem `-ref`. Também gastam tokens lendo spinner ou fazendo *polling* de logs. Esta seção descreve o que evita os dois problemas.

### Skill oficial

O repositório traz uma skill para assistentes em `skills/makercycle/SKILL.md`. Ela vai embutida no binário, então sempre corresponde à versão instalada. Ela ensina o assistente a:

- conferir `git status` e `.gitignore` antes de gastar tokens;
- montar com você um arquivo de referência (`## Objetivo`, `## Escopo / Arquivos prováveis`, `## Fora de escopo`, `## Critérios de aceite`) e só então rodar `makercycle -task "..." -ref <slug>.md`;
- escolher o `MC_PLAN_EFFORT` e as flags certas;
- executar o ciclo numa única chamada síncrona, sem polling;
- se recuperar de uma falha com base nos códigos de saída reais.

Há duas formas de instalar:

```bash
npx skills add operafex/makercycle   # a partir do repositório
makercycle -init                     # a partir do binário
```

O `makercycle -init` copia a skill para `.claude/skills/makercycle/SKILL.md`, `.gemini/skills/makercycle/SKILL.md` e `.agents/skills/makercycle/SKILL.md` em cada pasta de ferramenta que já existe, e substitui uma cópia desatualizada. Com `-init-skills`, as três cópias são criadas mesmo sem as pastas. Se nenhuma pasta de ferramenta existir, o `-init` mostra uma dica em vez de criá-las.

### Progresso em tempo real

Cada transição de etapa é gravada (de forma atômica) em `.makercycle/state/PROGRESS.json`. Campos: `run_id`, `demand`, `stage`, `stage_label`, `attempt`, `max_attempts`, `status` (`running`, `paused`, `done` ou `error`), `outcome`, `started_at`, `elapsed`, `tokens_in`, `tokens_out` e `log_file`.

Quando o stdout não é um terminal (por exemplo, quando um assistente executa o comando), o `makercycle` também imprime uma linha curta por transição no **stderr**. Um ciclo inteiro fica abaixo de 100 tokens:

```text
[E1/5] PLAN iniciado...
✓ E1 PLAN concluído em 02m14s | +42.1k tokens
...
✓ APPROVE_MERGE em 12m19s
```

Em um terminal nada muda: você continua vendo o spinner e o resumo de cada etapa.

Para acompanhar uma execução, abra outro terminal e rode:

```bash
makercycle -watch
```

Ele lê o `PROGRESS.json` em Go puro (sem LLM e sem chave de API), redesenha um painel pequeno e termina quando a execução acaba: `0` para `done` ou `paused`, `1` para `error`. Se o arquivo ainda não existir, ele espera.

Com `MC_NOTIFY="true"` (o padrão no `models.env`), o sistema também mostra uma notificação nativa ao fim de cada etapa e no desfecho. Usa `osascript` no macOS e `notify-send` no Linux. Se a ferramenta não estiver no `PATH`, nada acontece. Use `MC_NOTIFY="false"` para desligar.

### Refinar uma ideia (`-refine`)

```bash
makercycle -refine -task "exportar o relatório em CSV"
```

Antes da Etapa 1, roda uma entrevista curta no terminal: até 3 perguntas, com 3 minutos para responder cada uma. O primeiro timeout ou fim da entrada encerra a entrevista, e o agente registra o que ficou sem resposta como premissa. O resultado vai para `<docs>/references/<slug>.md`, com as quatro seções acima, e o `makercycle` pergunta se deve iniciar o ciclo completo com esse arquivo como `-ref`. Se você disser que não, ele imprime o comando para rodar depois.

O `-refine` não combina com `-demand`, `-resume` nem com `-stage` diferente de 1. Por padrão ele usa o modelo do PLANNER. Para usar um modelo mais barato, defina `MC_REFINE_MODEL` (por exemplo `haiku` com o `claude`) e, se precisar, `MC_REFINE_BIN` e `MC_REFINE_ARGS`. Cada chamada é registrada no `events.csv` como evento `S1R`.

## Execução isolada (Git worktree)

Por padrão, os agentes editam o seu workspace. Com `-worktree`, o ciclo roda num Git worktree separado e destacado; assim, uma execução reprovada não deixa código pela metade misturado ao seu trabalho local.

```bash
makercycle -task "exportar o relatório em CSV" -worktree
```

O `makercycle -setup` propõe o worktree em projetos grandes com commit no Git, junto com `MC_WORKTREE_APPLY_ON_APPROVE=true`. Se a aplicação da entrega aprovada conflitar com suas alterações locais, nada é alterado: o patch fica em `.makercycle/state/WORKTREE.patch` e a mensagem mostra o comando `git apply`.

O `-resume` também mantém as escolhas de `-graph` e `-knowledge-graph` da execução pausada, a menos que você passe a flag de novo.

| Flag ou chave | Efeito |
| :--- | :--- |
| `-worktree` / `MC_ISOLATE_WORKTREE` | Liga o isolamento. A flag tem prioridade sobre a chave. |
| `-worktree-dir` | Diretório-pai dos worktrees. Precisa ficar fora do repositório. Padrão: `~/.makercycle/worktrees/`. |
| `MC_WORKTREE_KEEP_ON_FAILURE` | `true` mantém o worktree depois de uma falha. Padrão: `false`. |
| `MC_WORKTREE_APPLY_ON_APPROVE` | `true` aplica a entrega aprovada nos seus arquivos, sem commit e sem mexer no índice. Padrão: `false`. |

O worktree é criado a partir do `HEAD`. Código não commitado fica de fora, e você é avisado quando houver algum. `.makercycle/` e a pasta de docs são copiados para lá, menos `secrets.env`, telemetria e logs. Log, telemetria e `PROGRESS.json` são gravados no seu repositório durante a execução. O arquivo da demanda e os demais arquivos de estado são copiados de volta no fim.

| Desfecho | Worktree | Seu repositório |
| :--- | :--- | :--- |
| Aprovado, com aplicação | Removido | Entrega aplicada |
| Aprovado, sem aplicação | Mantido | `.makercycle/state/WORKTREE.patch` salvo, com o comando para aplicar |
| Aprovado, patch em conflito | Mantido | Nada aplicado, patch salvo, `[AVISO]`, código de saída `0` |
| Aprovado sem mudança de código | Removido | Nada |
| Reprovado, erro, abortado ou interrompido | Removido, ou mantido com `MC_WORKTREE_KEEP_ON_FAILURE` | Patch salvo se houver mudanças |
| Pausa (cota ou checkpoint do `-manual`) | Mantido | `RESUME.env` aponta para ele |
| Falha ao copiar arquivos ou salvar o patch | Mantido | `[AVISO]` com o caminho |

O `WORKTREE.patch` é substituído ou removido quando a próxima execução isolada termina, então aplique ou copie antes disso. `makercycle -resume` volta ao worktree salvo, mesmo sem `-worktree`.

Limitações: arquivos ignorados pelo Git, como `node_modules` ou `vendor/`, não existem no worktree, e o seu comando de testes pode precisar instalá-los. Um `kill -9` pode deixar um worktree órfão. Para limpar à mão:

```bash
git worktree list
git worktree remove --force <caminho>
```
