# makercycle — guia para quem desenvolve o projeto

CLI em Go (`go 1.22`, sem dependências externas) que orquestra um ciclo de agentes de LLM
(SCOUT, PLANNER, CRITIC, MAKER, AUDITOR, GATEKEEPER) por meio de binários externos. Este arquivo
orienta o trabalho **no código do makercycle**. O contrato do PLANNER, que antes morava aqui, está em
`internal/assets/agents/01_PLANNER.md`.

## Layout

- `cmd/makercycle/`: `main.go` (flags e montagem) e `version.go` (`Version`, sobrescrita por `-ldflags "-X main.Version=..."`).
- `internal/`: um pacote por tema (`core`, `cycle`, `projectsetup`, `setupflow`, `knowledge`, `planning`, `telemetry`, `runlog`, `manualreview`, `agentskills`). `testutil` e os subpacotes `*test` guardam helpers de teste.
- `internal/assets/`: fonte única dos templates embutidos (contratos `agents/`, `profiles/`, `config/models.env`). Edite aqui, nunca em `.makercycle/`.
- `assets.go` (raiz): embute só `skills/makercycle/SKILL.md`, que fica nesse caminho por causa do `npx skills add`.
- `test/e2e/`: testes que rodam o binário real contra agentes falsos (`cycle_harness_test.go`) e testes de contrato do repositório (READMEs, `.gitignore`, workflows, templates).
- `docs/guides/`: guias do produto em `en/` e `pt-BR/`. `docs/logs`, `docs/demands` e `docs/references` são saída local do próprio ciclo.
- `.makercycle/` deste repositório é configuração local: `agents/`, `profiles/` e `config/models.env` são gerados por `makercycle -init` e ignorados pelo git. `project.env` e `skills/humanizer` são versionados.

## Comandos

```bash
make check    # gofmt, go vet e go test -race ./... (o mesmo que o CI roda)
make build    # compila ./makercycle
```

- Não rode `make install` nem `go install` para testar uma mudança: compile para uma pasta temporária (`go build -o "$(mktemp -d)/mc" ./cmd/makercycle`).
- O CI usa Go 1.22. Se o Go local for mais novo, confira também o `gofmt` da 1.22.
- A suíte leva de 30 s a 2 min, porque os testes e2e compilam e executam o binário.

## Convenções

- Teste comportamento, não texto do código-fonte. Para a fiação entre etapas, use o harness em `test/e2e`.
- Em `test/e2e`, testes que rodam o binário em subprocesso com diretórios e ambiente próprios (`newCycleHarness`, `parallelE2E`) rodam em paralelo. Quem usa `t.Setenv`, `os.Chdir`/`ChdirTemp` ou `cycletest.IsolateGit` mexe no processo de teste e fica serial.
- Teste unitário fica no pacote que ele cobre. Helpers de vários pacotes ficam em `internal/testutil`.
- Arquivos `.go` com no máximo ~500 linhas; divida por tema.
- Ao mudar um contrato de agente, perfil ou `models.env`, altere `internal/assets/` e rode `make check`.
- Documentação do usuário vive nos READMEs e em `docs/guides/`, sempre em inglês e português juntos.
- Nunca grave chaves de API em arquivos versionados: o lugar delas é `.makercycle/config/secrets.env`.
- Arquivos temporários ficam fora do repositório (`mktemp -d`).
