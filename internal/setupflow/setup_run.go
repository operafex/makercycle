package setupflow

import (
	"bufio"
	"errors"
	"fmt"
	"os"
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
	runScout manualreview.ScoutRunner, now func() time.Time) (out SetupOutcome, err error) {
	if now == nil {
		now = time.Now
	}
	tel := telemetry.NewSetup(scout.Model, now)
	out = SetupOutcome{RunID: tel.RunID, Stack: telemetry.SetupStackUnknown}
	defer func() { out.Status = tel.Finish(out.Stack, err) }()

	runlog.PrintBanner("ETAPA 0: SCAN — SETUP DE PROJETO EXISTENTE",
		fmt.Sprintf("Agente: %s (%s / %s)", scout.Alias, scout.Bin, scout.Model))

	fmt.Print("\nOnde está localizada a documentação atual do projeto? (ex: docs, wiki, README.md ou Enter para criar /docs): ")
	existingDocs, _ := reader.ReadString('\n')
	existingDocs = strings.TrimSpace(existingDocs)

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

	detected, ok, envErr := projectsetup.ConfirmSetupStack(reader, os.Stdout, projectsetup.ProjectEnvPath, ".", targetDocsDir, existingDocs)
	if envErr != nil {
		return out, fmt.Errorf("Erro ao gravar %s: %v", projectsetup.ProjectEnvPath, envErr)
	}
	detectedName := ""
	if ok {
		detectedName = detected.Name
		out.Stack = detected.Name
		runlog.LogEvent("STACK CONFIRMADA: %s (testes: %s)", detected.Name, detected.TestCmd)
	} else {
		fmt.Println("[AVISO] Stack não detectada automaticamente. O SCOUT tentará identificá-la.")
		runlog.LogEvent("AVISO: stack não detectada automaticamente")
	}

	if projectsetup.ShouldPromptDatabaseOnSetup(projectsetup.IsGreenfieldProject("."), projectsetup.CurrentDatabase(projectsetup.ProjectEnvPath, os.Getenv)) {
		if _, dbErr := projectsetup.ChooseDatabase(reader, os.Stdout, projectsetup.ProjectEnvPath, detectedName, "", projectsetup.DefaultPromptTimeout); dbErr != nil {
			fmt.Printf("[AVISO] Não foi possível salvar MC_DATABASE: %v\n", dbErr)
			runlog.LogEvent("AVISO: falha ao salvar MC_DATABASE: %v", dbErr)
		}
	}

	graphRes, graphErr := RunGuidedGraphSetup(reader, os.Stdout, projectsetup.ProjectEnvPath, SetupGraphDeps, projectsetup.DefaultPromptTimeout)
	if graphErr != nil {
		fmt.Printf("[AVISO] Não foi possível salvar a configuração dos grafos: %v\n", graphErr)
		runlog.LogEvent("AVISO: falha ao salvar configuração dos grafos: %v", graphErr)
	}
	runlog.LogEvent("GRAFOS: resposta=%v aceite=%v codegraph=%v graphify=%v", graphRes.Answered, graphRes.Accepted, graphRes.CodeGraph, graphRes.Graphify)

	scoutStart := now()
	stats, scoutErr := runScout(scout, targetDocsDir, existingDocs, detectedName, jsonMetrics)
	tel.RecordScout(stats, now().Sub(scoutStart).Seconds(), scoutErr)
	if scoutErr != nil {
		return out, scoutErr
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

func RunProjectSetup(reader *bufio.Reader, scout core.AgentBinding, defaultDocs string, jsonMetrics, manual bool) {
	var err error
	if manual {
		runner := manualreview.WrapScout(manualreview.Reviewer{Enabled: true, In: reader, Out: os.Stdout}, RunScoutAgentWithFeedback)
		_, err = RunProjectSetupWith(reader, scout, defaultDocs, jsonMetrics, runner, time.Now)
	} else {
		_, err = RunProjectSetupWith(reader, scout, defaultDocs, jsonMetrics, RunScoutAgent, time.Now)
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
