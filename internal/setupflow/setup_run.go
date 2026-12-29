package setupflow

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/manualreview"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/runlog"
	"github.com/operafex/makercycle/internal/telemetry"
)

// setupOutcome resume uma execução do -setup.
type SetupOutcome struct {
	RunID   string // RunID gravado em events.csv/runs.csv
	Status  string // setupRunStatusOK ou setupRunStatusError
	Stack   string // stack registrada na telemetria
	DocsDir string // pasta de documentação resolvida ("" se o erro veio antes)
}

// runProjectSetupWith executa o -setup (Etapa 0 / SCAN) registrando telemetria em sucesso e erro.
// Devolve error em vez de chamar fatal para que a execução seja gravada antes de qualquer os.Exit.
func RunProjectSetupWith(reader *bufio.Reader, scout core.AgentBinding, defaultDocs string, jsonMetrics bool,
	runScout manualreview.ScoutRunner, now func() time.Time, opts StepOptions) (out SetupOutcome, err error) {
	if now == nil {
		now = time.Now
	}
	tel := telemetry.NewSetup(scout.Model, now)
	out = SetupOutcome{RunID: tel.RunID, Stack: telemetry.SetupStackUnknown}
	defer func() { out.Status = tel.Finish(out.Stack, err) }()

	runlog.PrintBanner("ETAPA 0: SCAN — SETUP DE PROJETO EXISTENTE",
		fmt.Sprintf("Agente: %s (%s / %s)", scout.Alias, scout.Bin, scout.Model))

	// Projeto novo não tem documentação a localizar nem código para o SCOUT ler.
	greenfield := projectsetup.IsGreenfieldProject(".")
	existingDocs := ""
	if !greenfield && !opts.AssumeYes {
		fmt.Print("\nOnde está localizada a documentação atual do projeto? (ex: docs, wiki, README.md ou Enter para criar /docs): ")
		existingDocs, _ = reader.ReadString('\n')
		existingDocs = strings.TrimSpace(existingDocs)
	}

	targetDocsDir := defaultDocs
	if existingDocs != "" && !strings.HasSuffix(existingDocs, ".md") {
		targetDocsDir = strings.Trim(existingDocs, "/")
	}
	if targetDocsDir == "" {
		targetDocsDir = "docs"
	}
	out.DocsDir = targetDocsDir

	if e := core.EnsureMakerCycleDirs(); e != nil {
		return out, fmt.Errorf("Erro ao criar estrutura .makercycle/: %v", e)
	}
	if e := core.EnsureDocsDirs(targetDocsDir); e != nil {
		return out, fmt.Errorf("Erro ao criar estrutura de pastas em %s: %v", targetDocsDir, e)
	}
	runlog.StartRunLog(targetDocsDir, "stage0")
	runlog.LogBlock("CABEÇALHO DA EXECUÇÃO", runlog.BuildRunHeader(core.StackConfig{Name: "(n/a — Etapa 0 Scan)"}, []core.AgentBinding{scout},
		"", "", 0, 0, targetDocsDir))
	runlog.LogEvent("RunID da Etapa 0: %s", tel.RunID)

	if existingDocs == "" {
		if saved, readErr := readEnvFile(projectsetup.ProjectEnvPath); readErr == nil {
			existingDocs = saved["MC_EXISTING_DOCS"]
		}
	}
	steps, stepsErr := RunSetupSteps(reader, os.Stdout, StepsInput{DocsDir: targetDocsDir, ExistingDocs: existingDocs,
		Greenfield: greenfield, Options: opts, Deps: SetupGraphDeps})
	if stepsErr != nil {
		return out, fmt.Errorf("Erro ao gravar a configuração: %v", stepsErr)
	}
	detectedName := ""
	if steps.StackOK {
		detectedName = steps.Stack.Name
		out.Stack = steps.Stack.Name
		runlog.LogEvent("STACK CONFIRMADA: %s (testes: %s)", steps.Stack.Name, steps.Stack.TestCmd)
	} else {
		runlog.LogEvent("AVISO: stack não definida")
	}

	if greenfield {
		runlog.PrintBanner("ETAPA 0 CONCLUÍDA", fmt.Sprintf("Projeto novo: contexto inicial em /%s/PROJECT_CONTEXT.md (sem SCOUT).", targetDocsDir))
		return out, nil
	}
	if !steps.StackOK {
		fmt.Println("[AVISO] Stack não detectada automaticamente. O SCOUT tentará identificá-la.")
	}

	contextPath := filepath.Join(targetDocsDir, "PROJECT_CONTEXT.md")
	contextBefore, _ := os.ReadFile(contextPath)
	scoutStart := now()
	stats, scoutErr := runScout(scout, targetDocsDir, existingDocs, detectedName, jsonMetrics)
	tel.RecordScout(stats, now().Sub(scoutStart).Seconds(), scoutErr)
	if scoutErr != nil {
		return out, scoutErr
	}

	if markErr := removeInitialContextMarker(contextPath, contextBefore); markErr != nil {
		fmt.Printf("[AVISO] Não foi possível atualizar %s: %v\n", contextPath, markErr)
	}

	savedStack, loadErr := projectsetup.LoadProjectStack(projectsetup.ProjectEnvPath)
	out.Stack = telemetry.SetupStackLabel(detectedName, savedStack, loadErr)
	bannerMsg := fmt.Sprintf("Contexto salvo em /%s/PROJECT_CONTEXT.md.", targetDocsDir)
	if loadErr == nil {
		bannerMsg += fmt.Sprintf("\nStack salva: %s", savedStack.Name)
	} else {
		fmt.Printf("[AVISO] Stack não configurada em project.env (motivo: %v). O menu manual será exibido no -task.\n", loadErr)
		runlog.LogEvent("AVISO: stack não configurada em project.env: %v", loadErr)
	}
	bannerMsg += "\nDispare novas demandas com: makercycle -task \"...\""
	runlog.PrintBanner("ETAPA 0 CONCLUÍDA", bannerMsg)
	return out, nil
}

func RunProjectSetup(reader *bufio.Reader, scout core.AgentBinding, defaultDocs string, jsonMetrics, manual bool, opts StepOptions) {
	var err error
	if manual {
		runner := manualreview.WrapScout(manualreview.Reviewer{Enabled: true, In: reader, Out: os.Stdout}, RunScoutAgentWithFeedback)
		_, err = RunProjectSetupWith(reader, scout, defaultDocs, jsonMetrics, runner, time.Now, opts)
	} else {
		_, err = RunProjectSetupWith(reader, scout, defaultDocs, jsonMetrics, RunScoutAgent, time.Now, opts)
	}
	if err != nil {
		if errors.Is(err, manualreview.ErrAborted) {
			fmt.Println("[MANUAL] Execução abortada pelo usuário (ABORTED).")
			runlog.Finish(manualreview.ExitAbort)
			return
		}
		runlog.Fatal("%v", err)
	}
}
