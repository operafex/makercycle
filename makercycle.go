package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
)

type StackConfig struct {
	Name    string
	TestCmd string
	TypeCmd string
	LintCmd string
}

type AgentBinding struct {
	Label string // rótulo da Etapa (ex.: "ETAPA 1"); nome do campo mantido por compatibilidade
	Alias string
	Bin   string
	Model string
	Skill string
	Args  string
	Stage string // nome da etapa (ex.: PLAN), usado no spinner e nos logs
}

type TokenStats struct {
	Input     int
	Output    int
	Total     int
	Estimated bool
}

func (t *TokenStats) Add(other TokenStats) {
	t.Input += other.Input
	t.Output += other.Output
	t.Total += other.Total
	if other.Estimated {
		t.Estimated = true
	}
}

func (t TokenStats) Format() string {
	prefix := ""
	if t.Estimated {
		prefix = "~"
	}
	return fmt.Sprintf("%s%d in / %s%d out (%s%d total)", prefix, t.Input, prefix, t.Output, prefix, t.Total)
}

func main() {
	runID := newRunID()

	if err := loadEnvLayers(envLayerPaths); err != nil {
		fmt.Printf("[AVISO] %v\n", err)
	}
	if b, err := os.ReadFile(modelsEnvPath); err == nil {
		if msg := modelsEnvKeyWarning(apiKeysInModelsEnv(string(b))); msg != "" {
			fmt.Fprintln(yellowWriter(os.Stdout), msg)
		}
	}
	if b, err := os.ReadFile(projectEnvPath); err == nil {
		if msg := projectEnvKeyWarning(apiKeysInModelsEnv(string(b))); msg != "" {
			fmt.Fprintln(yellowWriter(os.Stdout), msg)
		}
	}

	setupMode := flag.Bool("setup", false, "Etapa 0 (Scan): analisa projeto existente e mapeia documentação")
	taskFlag := flag.String("task", "", "Descrição da nova demanda (salva automaticamente em /docs/demands/)")
	demandFlag := flag.String("demand", "", "Arquivo de demanda existente em <docsDir>/demands/ (ex.: 2026-11-17-x.md)")
	resumeFlag := flag.Bool("resume", false, "Retoma a execução interrompida a partir de .makercycle/state/RESUME.env")
	initMode := flag.Bool("init", false, "Inicializa o projeto: templates embutidos, models.env (herda da home), .gitignore, stack, skills e SCAN")
	forceSkills := flag.Bool("force-skills", false, "Com -init: reinstala/atualiza todas as skills configuradas, mesmo as já presentes")
	force := flag.Bool("force", false, "Com -init: sobrescreve .makercycle/agents/*.md com os templates embutidos")
	saveGlobal := flag.Bool("save-global", false, "Copia .makercycle/config/models.env para ~/.makercycle/config/models.env (herança global)")
	versionFlag := flag.Bool("version", false, "Imprime a versão do makercycle e sai")
	selectStackFlag := flag.Bool("select-stack", false, "Abre o menu de seleção de stack mesmo com .makercycle/config/project.env válido e salva a escolha")
	stageFlag := flag.Int("stage", 1, "Etapa inicial do MakerCycle: 1 a 5 (1: Plan, 2: Challenge, 3: Make, 4: Verify, 5: Gate)")
	maxAttempts := flag.Int("max-attempts", getEnvInt("MC_MAX_ATTEMPTS", 3), "Limite máximo de tentativas no loop (Circuit Breaker)")
	docsDirFlag := flag.String("docs-dir", getEnv("MC_DOCS_DIR", getEnv("MC_DEFAULT_DOCS_DIR", "docs")), "Diretório de documentação")
	var refFlags stringList
	flag.Var(&refFlags, "ref", "Arquivo de referência para enriquecer a demanda (repetível; caminho direto ou nome dentro de <DOCS_DIR>/references/)")
	manualFlag := flag.Bool("manual", false, "Pausa ao fim de cada etapa para revisão humana: [Enter]/c continua, r refaz com feedback, s salva checkpoint, q aborta")
	watchFlag := flag.Bool("watch", false, "Acompanha .makercycle/state/PROGRESS.json em tempo real (Go puro, sem LLM) até o fim da execução")
	refineFlag := flag.Bool("refine", false, "Antes da Etapa 1: entrevista curta (até 3 perguntas) e gera <docs>/references/<slug>.md; combine com -task")
	initSkillsFlag := flag.Bool("init-skills", false, "Com -init: provisiona a skill do makercycle em .claude/, .gemini/ e .agents/ mesmo sem as pastas existirem")
	jsonMetrics := flag.Bool("json-metrics", true, "Extrai contagem exata de tokens via --output-format json quando suportado")

	// Bindings desacoplados: troque via .makercycle/config/models.env ou flags CLI
	onbBin := flag.String("scout-bin", getEnv("MC_SCOUT_BIN", "claude"), "Binário da Etapa 0 (SCOUT)")
	onbModel := flag.String("scout-model", getEnv("MC_SCOUT_MODEL", "opus"), "Modelo da Etapa 0 (SCOUT)")
	onbArgs := flag.String("scout-args", getEnv("MC_SCOUT_ARGS", ""), "Argumentos extras do CLI da Etapa 0 (SCOUT)")

	archBin := flag.String("planner-bin", getEnv("MC_PLANNER_BIN", "claude"), "Binário da Etapa 1 (PLANNER)")
	archModel := flag.String("planner-model", getEnv("MC_PLANNER_MODEL", "opus"), "Modelo da Etapa 1 (PLANNER)")
	archSkill := flag.String("planner-skill", getEnv("MC_PLANNER_SKILL", "obra/superpowers"), "Skill da Etapa 1 (PLANNER)")
	archArgs := flag.String("planner-args", getEnv("MC_PLANNER_ARGS", ""), "Argumentos extras do CLI da Etapa 1 (PLANNER)")

	skepBin := flag.String("critic-bin", getEnv("MC_CRITIC_BIN", "agy"), "Binário da Etapa 2 (CRITIC)")
	skepModel := flag.String("critic-model", getEnv("MC_CRITIC_MODEL", "GPT-OSS 120B (Medium)"), "Modelo da Etapa 2 (CRITIC)")
	skepSkill := flag.String("critic-skill", getEnv("MC_CRITIC_SKILL", "google/elephant-goldfish-model"), "Skill da Etapa 2 (CRITIC)")
	skepArgs := flag.String("critic-args", getEnv("MC_CRITIC_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 2 (CRITIC)")

	buildBin := flag.String("maker-bin", getEnv("MC_MAKER_BIN", "agy"), "Binário da Etapa 3 (MAKER)")
	buildModel := flag.String("maker-model", getEnv("MC_MAKER_MODEL", "Gemini 3.8 Flash (High)"), "Modelo da Etapa 3 (MAKER)")
	buildArgs := flag.String("maker-args", getEnv("MC_MAKER_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 3 (MAKER)")
	buildSkill := flag.String("maker-skill", getEnv("MC_MAKER_SKILL", ""), "Skill(s) da Etapa 3 (MAKER), separadas por vírgula")

	sentBin := flag.String("auditor-bin", getEnv("MC_AUDITOR_BIN", "agy"), "Binário da Etapa 4B (AUDITOR)")
	sentModel := flag.String("auditor-model", getEnv("MC_AUDITOR_MODEL", "Claude Sonnet 4.6 (Thinking)"), "Modelo da Etapa 4B (AUDITOR)")
	sentSkill := flag.String("auditor-skill", getEnv("MC_AUDITOR_SKILL", "cloudflare/security-audit-skill"), "Skill da Etapa 4B (AUDITOR)")
	sentArgs := flag.String("auditor-args", getEnv("MC_AUDITOR_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 4B (AUDITOR)")

	arbBin := flag.String("gatekeeper-bin", getEnv("MC_GATEKEEPER_BIN", "agy"), "Binário da Etapa 5 (GATEKEEPER)")
	arbModel := flag.String("gatekeeper-model", getEnv("MC_GATEKEEPER_MODEL", "Claude Sonnet 4.6 (Thinking)"), "Modelo da Etapa 5 (GATEKEEPER)")
	arbArgs := flag.String("gatekeeper-args", getEnv("MC_GATEKEEPER_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 5 (GATEKEEPER)")
	arbSkill := flag.String("gatekeeper-skill", getEnv("MC_GATEKEEPER_SKILL", ""), "Skill(s) da Etapa 5 (GATEKEEPER), separadas por vírgula")

	uiSkill := flag.String("ui-skill", uiSkillFromEnv(os.Getenv), "Skill de UI anexada ao MAKER/GATEKEEPER quando o PLAN.md marca UI_SKILL: REQUIRED (MC_UI_SKILL)")
	noUI := flag.Bool("no-ui", false, "Desliga a injeção da skill de UI nesta execução, ignorando o UI_SKILL do PLAN.md")

	graphFlag := flag.Bool("graph", false, "Gera .makercycle/state/IMPACT.md via MC_GRAPH_BIN antes do PLANNER (opt-in; também MC_GRAPH_ENABLED=true)")
	knowledgeGraphFlag := flag.Bool("knowledge-graph", false, "Gera .makercycle/state/KNOWLEDGE_IMPACT.md via MC_KNOWLEDGE_GRAPH_BIN (Graphify) antes do PLANNER (opt-in; também MC_KNOWLEDGE_GRAPH_ENABLED=true)")
	graphifyAdapterFlag := flag.String("graphify-adapter", "", "Modo adaptador: executa graphify query <alvo> e imprime JSON para MC_KNOWLEDGE_GRAPH_BIN")
	abDirFlag := flag.String("ab-dir", "", "Experimento A/B: pasta FORA do repositório para os registros (padrão com -ab-arm: ~/.makercycle/experiments/<repo>/<AAAA-MM-DD>/)")
	abArmFlag := flag.String("ab-arm", "", "Experimento A/B: nome do braço (ex.: A-high-sem-grafo, B-high-codegraph); ativa o registro")
	abExpectedFlag := flag.String("ab-expected", "", "Experimento A/B: arquivos gabarito separados por vírgula (recall/precisão do IMPACT.md)")

	worktreeFlag := flag.Bool("worktree", false, "Executa o ciclo num git worktree isolado, criado do HEAD (também MC_ISOLATE_WORKTREE=true)")
	worktreeDirFlag := flag.String("worktree-dir", "", "Pasta-mãe dos worktrees, fora do repositório (padrão: ~/.makercycle/worktrees)")

	os.Args = normalizeManualArgs(os.Args)
	flag.Parse()

	if *versionFlag {
		fmt.Println(GetVersion())
		return
	}

	// Modo adaptador do Graphify (PRD 3, G2): roda antes de logs, RESUME, .makercycle/ e autenticação.
	if *graphifyAdapterFlag != "" {
		if err := runGraphifyAdapter(context.Background(), *graphifyAdapterFlag, os.Getenv, execGraphRunner, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	// Monitor local (PRD 4, A3): Go puro, sem LLM e sem chave de API; roda antes de validar flags e de criar .makercycle/.
	if *watchFlag {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		st, werr := runWatch(ctx, watchConfig{Path: progressPath, Out: os.Stdout, TTY: isTerminal(os.Stdout), Interval: time.Second, Now: time.Now})
		stop()
		if werr != nil && !errors.Is(werr, context.Canceled) {
			fmt.Fprintln(os.Stderr, werr)
			os.Exit(1)
		}
		os.Exit(watchExitCode(st))
	}

	setFlags := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })

	if *initSkillsFlag && !*initMode {
		fatal("a flag -init-skills só pode ser usada junto com -init")
	}

	if *saveGlobal {
		home, homeErr := os.UserHomeDir()
		if homeErr != nil {
			fatal("Erro no -save-global: %v", homeErr)
		}
		gp, gpErr := globalModelsEnvPath(home)
		if gpErr == nil {
			gpErr = saveGlobalModelsEnv(modelsEnvPath, gp)
		}
		if gpErr != nil {
			fatal("Erro no -save-global: %v", gpErr)
		}
		fmt.Printf("[OK] %s salvo em %s (herança global para novos projetos).\n", modelsEnvPath, gp)
		if !*initMode {
			finish(0)
			return
		}
	}

	if err := validateRunFlags(*taskFlag, *demandFlag, *resumeFlag, setFlags["stage"]); err != nil {
		fatal("%v", err)
	}
	if err := validateRefineFlags(*refineFlag, *demandFlag, *resumeFlag, *stageFlag, setFlags["stage"]); err != nil {
		fatal("%v", err)
	}

	if err := ensureMakerCycleDirs(); err != nil {
		fatal("Erro ao criar estrutura .makercycle/: %v", err)
	}

	scout := AgentBinding{Label: "ETAPA 0", Stage: "SCAN", Alias: "SCOUT", Bin: *onbBin, Model: *onbModel, Args: *onbArgs}
	planner := AgentBinding{Label: "ETAPA 1", Stage: "PLAN", Alias: "PLANNER", Bin: *archBin, Model: *archModel, Skill: *archSkill, Args: *archArgs}
	critic := AgentBinding{Label: "ETAPA 2", Stage: "CHALLENGE", Alias: "CRITIC", Bin: *skepBin, Model: *skepModel, Skill: *skepSkill, Args: *skepArgs}
	maker := AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Bin: *buildBin, Model: *buildModel, Skill: *buildSkill, Args: *buildArgs}
	auditor := AgentBinding{Label: "ETAPA 4B", Stage: "VERIFY: HARDEN", Alias: "AUDITOR", Bin: *sentBin, Model: *sentModel, Skill: *sentSkill, Args: *sentArgs}
	gatekeeper := AgentBinding{Label: "ETAPA 5", Stage: "GATE", Alias: "GATEKEEPER", Bin: *arbBin, Model: *arbModel, Skill: *arbSkill, Args: *arbArgs}

	reader := bufio.NewReader(os.Stdin)

	// =========================================================================
	// -init: verificação de binários, instalação de skills e estrutura de pastas
	// =========================================================================
	if *initMode {
		initDocs := strings.Trim(strings.TrimSpace(*docsDirFlag), "/")
		if initDocs == "" {
			initDocs = "docs"
		}
		runInit(initOptions{
			DocsDir:     initDocs,
			Agents:      []AgentBinding{scout, planner, critic, maker, auditor, gatekeeper},
			Force:       *force,
			ForceSkills: *forceSkills,
			InitSkills:  *initSkillsFlag,
			JSONMetrics: *jsonMetrics,
			SetFlags:    setFlags,
			Reader:      reader,
		})
		return
	}

	authMode, err := resolveAuthMode(os.Getenv("MC_AUTH_MODE"))
	if err != nil {
		fatal("%v", err)
	}
	projectKeys, keysErr := readProjectAPIKeys(projectEnvPath)
	if keysErr != nil {
		fmt.Printf("[AVISO] %v\n", keysErr)
	}
	if err := validateAuthConfig(authMode, projectAwareGetenv(projectKeys, os.Getenv)); err != nil {
		fatal("%v", err)
	}
	omni := loadOmniRouteConfig(os.Getenv)

	// =========================================================================
	// ETAPA 0 — SCAN (-setup): ANÁLISE DE PROJETO EXISTENTE
	// =========================================================================
	manual := *manualFlag
	if *setupMode {
		if manual {
			defaultPromptTimeout = manualDatabasePromptTimeout
		}
		runProjectSetup(reader, scout, *docsDirFlag, *jsonMetrics, manual)
		finish(0)
		return
	}

	docsDir := strings.Trim(strings.TrimSpace(*docsDirFlag), "/")
	if docsDir == "" {
		docsDir = "docs"
	}

	wtCfg, err := resolveWorktreeConfig(setFlags["worktree"], *worktreeFlag, *worktreeDirFlag, *resumeFlag, os.Getenv)
	if err != nil {
		fatal("%v", err)
	}
	var wt *worktreeSession // nil = sem isolamento
	mainDir, err := os.Getwd()
	if err != nil {
		fatal("%v", err)
	}

	var (
		startStage   int
		firstAttempt = 1
		stack        StackConfig
		demandFile   string
		task         = strings.TrimSpace(*taskFlag)
	)

	if *resumeFlag {
		st, err := loadResumeState(resumeEnvPath)
		if err != nil {
			fatal("%v", err)
		}
		startStage = st.Stage
		firstAttempt = st.Attempt
		if strings.TrimSpace(st.Demand) != "" {
			df, err := resolveDemandFlag(st.Demand, docsDir)
			if err != nil {
				fatal("%v", err)
			}
			demandFile = df
		}
		resStack, err := resumeStack(st.Stack, projectEnvPath, ".")
		if err != nil {
			fatal("%v", err)
		}
		stack = resStack
		manual = resolveManualMode(st.Manual, *manualFlag, setFlags["manual"])
		if st.Worktree != "" {
			if wt, err = attachWorktree(wtCfg, mainDir, docsDir, st); err != nil {
				fatal("%v", err)
			}
		} else if wtCfg.Enabled {
			fmt.Println("[AVISO] A execução pausada não usava worktree; a retomada segue sem isolamento.")
		}
	} else {
		var stageErr error
		startStage, stageErr = resolveStage(*stageFlag)
		if stageErr != nil {
			fatal("%v", stageErr)
		}

		if *demandFlag != "" {
			df, err := resolveDemandFlag(*demandFlag, docsDir)
			if err != nil {
				fatal("%v", err)
			}
			demandFile = df
		}

		s, err := resolveRunStack(reader, os.Stdout, projectEnvPath, *selectStackFlag)
		if err != nil {
			fatal("%v", err)
		}
		stack = s

		if wtCfg.Enabled {
			// Valida antes de registrar a demanda; o worktree só é criado antes da Etapa 1.
			home, _ := os.UserHomeDir()
			if wt, err = planWorktree(wtCfg, mainDir, home, docsDir, runID); err != nil {
				fatal("%v", err)
			}
			if dirty, dirtyErr := gitWorkspaceDirty(docsDir); dirtyErr == nil && dirty {
				fmt.Println("[AVISO] Há alterações não commitadas: elas ficam fora do worktree, que é criado a partir do HEAD.")
			}
		}
	}

	if manual {
		defaultPromptTimeout = manualDatabasePromptTimeout
	}
	reviewer := manualReviewer{Enabled: manual, In: reader, Out: os.Stdout, DocsDir: docsDir}

	if demandFile != "" {
		t, err := demandTitle(demandFile)
		if err == nil && (startStage == 1 || task == "") {
			task = t
		}
	}

	// -refine (PRD 4, A4): entrevista curta, grava <docs>/references/<slug>.md e injeta como -ref.
	if *refineFlag {
		if task == "" {
			fmt.Print("\nDescreva a ideia inicial para o -refine: ")
			input, _ := reader.ReadString('\n')
			task = strings.TrimSpace(input)
		}
		refiner := resolveRefineBinding(planner, os.Getenv)
		printBanner("REFINAMENTO — -refine", fmt.Sprintf("Modelo: %s (%s) | até %d perguntas", refiner.Model, refiner.Bin, refineMaxQuestions))
		res, rerr := runRefine(task, docsDir, refineDeps{
			Run: func(p string) (string, TokenStats, error) {
				start := time.Now()
				r := runAgentStep(refiner, p, *jsonMetrics, authMode, omni)
				recordEventTelemetry(runID, "S1R", refiner.Alias, r.Model, 1, r.Stats, time.Since(start).Seconds())
				if r.Quota {
					return r.Output, r.Stats, errors.New("limite de cota/tokens atingido")
				}
				return r.Output, r.Stats, r.Err
			},
			In: reader, Out: os.Stdout, Timeout: defaultPromptTimeout,
			ContextPath: filepath.Join(docsDir, "PROJECT_CONTEXT.md"),
		})
		if rerr != nil {
			fatal("%v", rerr)
		}
		if !res.Start {
			finish(0)
		}
		refFlags = append(refFlags, res.RefName)
	}

	refs, refErr := resolveReferences(refFlags, docsDir)
	if refErr != nil {
		fatal("%v", refErr)
	}
	if len(refs) > 0 && startStage > 1 {
		fmt.Println("[AVISO] -ref só é usado pelo PLANNER (Etapa 1); ignorado ao iniciar a partir da Etapa", startStage)
		refs = nil
	}

	if startStage == 1 && task == "" && demandFile == "" {
		fmt.Print("\nDescreva a nova demanda ou feature: ")
		input, _ := reader.ReadString('\n')
		task = strings.TrimSpace(input)
		if task == "" {
			fatal("A descrição da demanda não pode estar vazia na Etapa 1.")
		}
	}

	modelsSummary := fmt.Sprintf("F1:%s | F2:%s | F3:%s | F4B:%s | F5:%s",
		planner.Model, critic.Model, maker.Model, auditor.Model, gatekeeper.Model)

	// Log completo da execução em <DOCS_DIR>/logs/ (um arquivo por execução).
	logSuffix := fmt.Sprintf("stage%d", startStage)
	if task != "" {
		logSuffix = slugify(task)
	}
	startRunLog(docsDir, logSuffix)
	logName := ""
	if runLog != nil {
		logName = runLog.Name
	}

	if demandFile == "" && task != "" {
		demandFile = registerDemandInDocs(docsDir, stack.Name, task, modelsSummary, logName, refs)
		fmt.Printf("\n[DOCS] Demanda registrada em: %s\n", demandFile)
	}

	logBlock("CABEÇALHO DA EXECUÇÃO", buildRunHeader(stack, []AgentBinding{planner, critic, maker, auditor, gatekeeper},
		task, demandFile, startStage, *maxAttempts, docsDir))
	if len(refs) > 0 {
		fmt.Printf("[DOCS] Referências anexadas à demanda: %s\n", strings.Join(refs, ", "))
		logEvent("Referências anexadas à demanda: %s", strings.Join(refs, ", "))
	}

	var totalTokens TokenStats
	notifyEnabled, err := resolveNotifyEnabled(os.Getenv)
	if err != nil {
		fatal("%v", err)
	}
	progressLog := ""
	if runLog != nil {
		progressLog = runLog.Path
	}
	progress := newProgressReporter(progressConfig{Path: wt.MainPath(progressPath), Lines: progressLinesWriter(isTerminal(os.Stdout), os.Stderr),
		Notify: newNotifier(notifyEnabled, runtime.GOOS, exec.LookPath, startDetached), Now: time.Now,
		RunID: runID, Demand: demandFile, LogFile: progressLog, MaxAttempts: *maxAttempts})
	activeProgress = progress
	tracker := newStageTrackerWithProgress(os.Stdout, progress)

	if startStage <= 1 && shouldPromptDatabaseOnTask(currentDatabase(projectEnvPath, os.Getenv), task) {
		if _, dbErr := chooseDatabase(reader, os.Stdout, projectEnvPath, stack.Name, task, defaultPromptTimeout); dbErr != nil {
			fmt.Printf("[AVISO] Não foi possível salvar MC_DATABASE: %v\n", dbErr)
			logEvent("AVISO: falha ao salvar MC_DATABASE: %v", dbErr)
		}
	}
	database := currentDatabase(projectEnvPath, os.Getenv)

	// Perfil de esforço do planejamento (PRD 1 v2.2): valida na fronteira, antes da Etapa 1.
	planEffortLevel, err := resolvePlanEffort(os.Getenv)
	if err != nil {
		fatal("%v", err)
	}
	planMaxFiles, err := resolvePlanMaxFiles(os.Getenv, planEffortLevel)
	if err != nil {
		fatal("%v", err)
	}
	effortPrompt, err := plannerEffortInstruction(embeddedProfilesFS, planEffortLevel, planMaxFiles)
	if err != nil {
		fatal("Perfil de esforço %q: %v", planEffortLevel, err)
	}
	planStats := planTelemetry{Effort: planEffortLevel}
	if planEffortLevel != planEffortLow {
		logEvent("Perfil de esforço do PLANNER: %s", planEffortLevel)
	}

	// Grafo de impacto, zonas proibidas e experimento A/B (PRD 2 v2.1): valida na fronteira.
	graphEnabled, err := resolveGraphEnabled(setFlags["graph"], *graphFlag, os.Getenv)
	if err != nil {
		fatal("%v", err)
	}
	graphCfg := resolveGraphConfig(os.Getenv, graphEnabled)
	knowledgeEnabled, err := resolveKnowledgeEnabled(setFlags["knowledge-graph"], *knowledgeGraphFlag, os.Getenv)
	if err != nil {
		fatal("%v", err)
	}
	knowledgeCfg := resolveKnowledgeConfig(os.Getenv, knowledgeEnabled)
	forbiddenPaths, err := resolveForbiddenPaths(os.Getenv)
	if err != nil {
		fatal("%v", err)
	}
	if len(forbiddenPaths) > 0 {
		logEvent("Caminhos proibidos (MC_FORBIDDEN_PATHS): %s", strings.Join(forbiddenPaths, ", "))
	}
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	runStart := time.Now()
	expCfg, err := resolveExperimentConfig(*abDirFlag, *abArmFlag, *abExpectedFlag, home, cwd, time.Now())
	if err != nil {
		fatal("%v", err)
	}

	preflightSkills(stageSkills(startStage, planner, critic, auditor))

	modeNote := ""
	if manual {
		modeNote = " | Modo: manual"
		logEvent("Modo -manual ativo: pausa ao fim de cada etapa")
	}
	printBanner("MAKERCYCLE INICIADO",
		fmt.Sprintf("Stack: %s | Docs: /%s | Max Tentativas: %d%s\nBindings: %s", stack.Name, docsDir, *maxAttempts, modeNote, modelsSummary))

	handleQuotaPause := func(stage int, stageLabel string, res AgentResult, attempt int) {
		st := ResumeState{
			Stage:   stage,
			Demand:  demandFile,
			Stack:   stack.Name,
			Attempt: attempt,
			Manual:  manual,
		}
		st = activeWorktree.WithResume(st)
		activeWorktree.SetOutcome(worktreePaused)
		if err := writeResumeState(activeWorktree.MainPath(resumeEnvPath), st); err != nil {
			fatal("Erro ao salvar estado de retomada: %v", err)
		}
		report := quotaInterruptionReport(st, stageLabel, formatResetETA(time.Now(), res.ResetIn, res.HasReset))
		fmt.Print(report)
		logBlock("INTERRUPÇÃO POR COTA/TOKENS", report)
		if demandFile != "" {
			updateDemandStatus(demandFile, "QUOTA_PAUSED", attempt, totalTokens)
		}
		recordRunTelemetryPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, "QUOTA_PAUSED", "Limite de cota/tokens atingido", planStats)
		finish(exitQuota)
	}

	// Encerramentos do modo -manual: [s] salva checkpoint (sai com 0) e [q] aborta (sai com 6).
	handleManualSave := func(stageCode string, attempt int, specApproved bool) {
		next, err := manualResumeStage(stageCode, specApproved)
		if err != nil {
			fatal("%v", err)
		}
		st := ResumeState{Stage: next, Demand: demandFile, Stack: stack.Name, Attempt: attempt, Manual: true}
		st = activeWorktree.WithResume(st)
		activeWorktree.SetOutcome(worktreePaused)
		resumePath := activeWorktree.MainPath(resumeEnvPath)
		if err := writeResumeState(resumePath, st); err != nil {
			fatal("Erro ao salvar estado de retomada: %v", err)
		}
		msg := fmt.Sprintf("[MANUAL] Checkpoint salvo em %s (retomada na Etapa %d). Continue com: makercycle -resume", resumePath, next)
		fmt.Println(msg)
		logEvent("%s", msg)
		recordRunTelemetryPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, manualSaveStatus, "Checkpoint salvo no modo -manual após "+stageCode, planStats)
		progress.Finish(progressPaused, "CHECKPOINT")
		finish(0)
	}
	handleManualAbort := func(stageCode string, attempt int) {
		updateDemandStatus(demandFile, manualAbortStatus, attempt, totalTokens)
		recordRunTelemetryPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, manualAbortStatus, "Execução abortada pelo usuário no modo -manual após "+stageCode, planStats)
		printBanner("MAKERCYCLE ABORTADO — MODO MANUAL",
			fmt.Sprintf("Execução abortada pelo usuário após a etapa %s | Gasto Total: %s", stageCode, totalTokens.Format()))
		finish(exitManualAbort)
	}
	// pending = tokens ainda não somados a totalTokens (só não-zero nas E1/E2, cujo total é somado pelo runSpecLoop).
	handleManualAction := func(stageCode, action string, err error, attempt int, specApproved bool, pending TokenStats) {
		if err != nil {
			fatal("%v", err)
		}
		switch action {
		case manualActionSave:
			totalTokens.Add(pending)
			handleManualSave(stageCode, attempt, specApproved)
		case manualActionAbort:
			totalTokens.Add(pending)
			handleManualAbort(stageCode, attempt)
		}
	}

	// =========================================================================
	// ETAPA 1 (PRÉ) — MAPA DE IMPACTO: IMPACT.md via CLI de grafo externa (opt-in, PRD 2 v2.1)
	// =========================================================================
	var impactOut impactOutcome
	var knowledgeOut knowledgeOutcome
	if startStage <= 1 {
		clearImpactState(impactReportPath, impactTargetsPath)
		if graphCfg.Enabled {
			printBanner("ETAPA 1 (PRÉ): MAPA DE IMPACTO — GRAFO",
				fmt.Sprintf("Binário: %s | Consulta: %s", graphCfg.Bin, graphCfg.Args))
			impactDeps := newImpactDeps(docsDir)
			impactDeps.ExtractTargets = func(t string) ([]string, error) {
				start := time.Now()
				res := runAgentStep(planner, buildImpactTargetsPrompt(t, docsDir), *jsonMetrics, authMode, omni)
				recordEventTelemetry(runID, "S1T", planner.Alias, res.Model, 1, res.Stats, time.Since(start).Seconds())
				totalTokens.Add(res.Stats)
				if res.Quota {
					return nil, errors.New("limite de cota/tokens atingido")
				}
				if res.Err != nil {
					return nil, res.Err
				}
				content, readErr := readFile(impactTargetsPath)
				if readErr != nil {
					return nil, readErr
				}
				return parseImpactTargets(content), nil
			}
			var impactErr error
			impactOut, impactErr = generateImpact(context.Background(), graphCfg, task, impactDeps)
			if impactErr != nil {
				fatal("%v", impactErr)
			}
			for _, w := range impactOut.Warnings {
				fmt.Printf("[AVISO] %s\n", w)
				logEvent("AVISO: %s", w)
			}
			if impactOut.Status == impactGenerated {
				if wErr := writeImpactReport(impactReportPath, impactOut.Report); wErr != nil {
					fmt.Printf("[AVISO] Não foi possível gravar %s: %v\n", impactReportPath, wErr)
					logEvent("AVISO: falha ao gravar %s: %v", impactReportPath, wErr)
				} else if content, rErr := readFile(impactReportPath); rErr == nil {
					logBlock(impactReportPath, content)
				}
			}
			recordEventTelemetry(runID, "S1G", "GRAPH", graphCfg.Bin, 1, TokenStats{}, impactOut.Duration.Seconds())
		}

		// Grafo de conhecimento (PRD 3): independente do CodeGraph; qualquer falha vira [AVISO] e o ciclo segue.
		clearKnowledgeState()
		if knowledgeCfg.Enabled {
			printBanner("ETAPA 1 (PRÉ): MAPA DE CONHECIMENTO — GRAFO DOCUMENTAL",
				fmt.Sprintf("Binário: %s | Consulta: %s", knowledgeCfg.Bin, knowledgeCfg.Args))
			logBase := ""
			if runLog != nil {
				logBase = filepath.Base(runLog.Path)
			}
			knowledgeOut = generateKnowledgeImpact(context.Background(), knowledgeCfg, task, impactOut.Report.Targets, docsDir, newKnowledgeDeps(docsDir, logBase))
			for _, w := range knowledgeOut.Warnings {
				fmt.Printf("[AVISO] %s\n", w)
				logEvent("AVISO: %s", w)
			}
			if knowledgeOut.Status == impactGenerated {
				if wErr := writeKnowledgeReport(knowledgeImpactPath, knowledgeOut.Report, docsDir); wErr != nil {
					fmt.Printf("[AVISO] Não foi possível gravar %s: %v\n", knowledgeImpactPath, wErr)
					logEvent("AVISO: falha ao gravar %s: %v", knowledgeImpactPath, wErr)
				} else if content, rErr := readFile(knowledgeImpactPath); rErr == nil {
					logBlock(knowledgeImpactPath, content)
				}
			}
			recordEventTelemetry(runID, "S1K", "KNOWLEDGE_GRAPH", knowledgeCfg.Bin, 1, TokenStats{}, knowledgeOut.Duration.Seconds())
		}
	} else {
		if graphCfg.Enabled {
			fmt.Println("[AVISO] -graph só gera o IMPACT.md ao iniciar na Etapa 1; reaproveitando o existente, se houver")
		}
		if knowledgeCfg.Enabled {
			fmt.Println("[AVISO] -knowledge-graph só gera o KNOWLEDGE_IMPACT.md ao iniciar na Etapa 1; reaproveitando o existente, se houver")
		}
	}
	impactReady := impactAvailable(impactReportPath)
	knowledgeReady := knowledgeAvailable(knowledgeImpactPath)

	// Experimento A/B (PRD 2 v2.1, L8): os registros são gravados fora do repositório ao fim da execução.
	if expCfg.Enabled {
		head, _ := gitHeadCommit()
		dirty, dirtyErr := gitWorkspaceDirty(docsDir)
		expRun := experimentRun{
			RunID: runID, Demand: demandFile, Head: head, PlanEffort: string(planEffortLevel),
			GraphEnabled: graphCfg.Enabled, GraphBin: graphCfg.Bin, GraphVersion: impactOut.Report.GraphVersion,
			KnowledgeEnabled: knowledgeCfg.Enabled, KnowledgeBin: knowledgeCfg.Bin,
			Version: GetVersion(), DocsDir: docsDir, StartedAt: runStart,
			WorkspaceClean: dirtyErr == nil && !dirty,
			Models: map[string]string{
				"PLANNER":    planner.Bin + "/" + planner.Model,
				"CRITIC":     critic.Bin + "/" + critic.Model,
				"MAKER":      maker.Bin + "/" + maker.Model,
				"AUDITOR":    auditor.Bin + "/" + auditor.Model,
				"GATEKEEPER": gatekeeper.Bin + "/" + gatekeeper.Model,
			},
		}
		experimentHook = func(status string, tokens TokenStats, plan planTelemetry) {
			experimentHook = nil // finaliza uma vez só
			res := experimentResult{
				Status: status, Tokens: tokens, Plan: plan, Duration: time.Since(runStart),
				GraphDuration: impactOut.Duration, KnowledgeDuration: knowledgeOut.Duration, Forbidden: forbiddenPaths, FinishedAt: time.Now(),
			}
			res.Changed, _ = gitChangedFiles()
			res.Diff, _ = execCapture("git", []string{"diff", "HEAD"})
			if planContent, rErr := readFile(planFilePath); rErr == nil {
				res.Tasks = parsePlanTasks(planContent)
			}
			if impactAvailable(impactReportPath) {
				if impactContent, rErr := readFile(impactReportPath); rErr == nil {
					res.ImpactAvailable = true
					res.ImpactFiles = parseImpactFiles(impactContent)
				}
			}
			if knowledgeAvailable(knowledgeImpactPath) {
				if knowledgeContent, rErr := readFile(knowledgeImpactPath); rErr == nil {
					res.KnowledgeAvailable = true
					res.KnowledgeFiles = parseKnowledgeFiles(knowledgeContent)
				}
			}
			logPath := ""
			if runLog != nil {
				logPath = runLog.Path
			}
			if fErr := finalizeExperiment(expCfg, expRun, res, experimentArtifacts(logPath)); fErr != nil {
				fmt.Printf("[AVISO] Falha ao gravar o registro do experimento A/B: %v\n", fErr)
				logEvent("AVISO: falha ao gravar o registro do experimento A/B: %v", fErr)
				return
			}
			msg := fmt.Sprintf("[A/B] Registro salvo em %s", experimentRunDir(expCfg, runID))
			fmt.Println(msg)
			logEvent("%s", msg)
		}
	}

	// Os mapas e o experimento A/B já foram preparados na main: daqui em diante os agentes rodam no worktree.
	refs, err = wt.Enter(demandFile, refs)
	if err != nil {
		fatal("Falha ao preparar o worktree: %v", err)
	}
	if wt != nil {
		activeWorktree = wt
		msg := fmt.Sprintf("[WORKTREE] Execução isolada em %s", wt.WorkDir)
		fmt.Println(msg)
		logEvent("%s", msg)
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		go func() {
			<-signals
			interrupted.Store(true)
			finish(exitInterrupted)
		}()
	}

	// =========================================================================
	// ETAPAS 1 e 2 — PLAN (PLANNER) <-> CHALLENGE (CRITIC): loop autônomo até MC_MAX_ATTEMPTS
	// =========================================================================
	if startStage <= 2 {
		criticAttempt := 1
		var specTokens TokenStats // tokens de todas as execuções das E1/E2 (inclui os [r] do modo -manual)
		deps := specLoopDeps{
			RunPlanner: func(a int) AgentResult {
				var res AgentResult
				var acc TokenStats
				action, err := reviewer.Review("E1", func(fb string) bool {
					printBanner(fmt.Sprintf("ETAPA 1: PLAN — PLANNER (Tentativa %d/%d)", a, *maxAttempts),
						fmt.Sprintf("Skill: %s | Modelo: %s (%s)%s", planner.Skill, planner.Model, planner.Bin, planEffortBannerSuffix(planEffortLevel, planMaxFiles)))
					prompt := appendManualFeedback(withDatabaseContext(buildPlannerPrompt(planner.Skill, docsDir, stack.Name, task, demandFile, refs, a)+effortPrompt+impactPlannerInstruction(impactReady)+knowledgePlannerInstruction(knowledgeReady)+forbiddenPathsInstruction("PLANNER", forbiddenPaths), database), fb)
					start := time.Now()
					progress.StageStart("S1", a)
					res = runAgentStep(planner, prompt, *jsonMetrics, authMode, omni)
					recordEventTelemetry(runID, "S1", planner.Alias, res.Model, a, res.Stats, time.Since(start).Seconds())
					acc.Add(res.Stats)
					specTokens.Add(res.Stats)
					ok := !res.Quota && res.Err == nil
					if ok {
						reportTokens(planner, res.Stats)
						tracker.Finish("S1", time.Since(start), res.Stats)
					}
					return ok
				})
				res.Stats = acc
				handleManualAction("E1", action, err, 1, false, specTokens)
				return res
			},
			RunCritic: func(a int) AgentResult {
				criticAttempt = a
				var res AgentResult
				var acc TokenStats
				action, err := reviewer.Review("E2", func(fb string) bool {
					_ = os.Remove(specReviewPath) // um [r] não pode ler o parecer da execução anterior
					printBanner(fmt.Sprintf("ETAPA 2: CHALLENGE — CRITIC (Tentativa %d/%d)", a, *maxAttempts),
						fmt.Sprintf("Skill: %s | Modelo: %s (%s)", critic.Skill, critic.Model, critic.Bin))
					prompt := appendManualFeedback(buildCriticPrompt(critic.Skill, docsDir)+criticEffortInstruction(planEffortLevel, planMaxFiles)+criticImpactInstruction(impactReady)+criticKnowledgeInstruction(knowledgeReady)+forbiddenPathsInstruction("CRITIC", forbiddenPaths), fb)
					start := time.Now()
					progress.StageStart("S2", a)
					res = runAgentStep(critic, prompt, *jsonMetrics, authMode, omni)
					recordEventTelemetry(runID, "S2", critic.Alias, res.Model, a, res.Stats, time.Since(start).Seconds())
					acc.Add(res.Stats)
					specTokens.Add(res.Stats)
					ok := !res.Quota && res.Err == nil
					if ok {
						reportTokens(critic, res.Stats)
						tracker.Finish("S2", time.Since(start), res.Stats)
					}
					return ok
				})
				res.Stats = acc
				specApproved := false
				if action == manualActionSave {
					review, _ := readFile(specReviewPath)
					specApproved = strings.Contains(review, specApprovedMarker)
				}
				handleManualAction("E2", action, err, 1, specApproved, specTokens)
				return res
			},
			ClearReview: func() { _ = os.Remove(specReviewPath) }, // evita ler um parecer de rodada anterior
			ReadReview: func() (string, error) {
				c, err := readFile(specReviewPath)
				if err == nil {
					logBlock(specReviewPath+" (tentativa "+strconv.Itoa(criticAttempt)+")", c)
				}
				return c, err
			},
			Out: os.Stdout,
		}
		outcome := runSpecLoop(specLoopConfig{StartStage: startStage, MaxAttempts: *maxAttempts}, deps)
		totalTokens.Add(outcome.Tokens)
		planStats = collectPlanTelemetryAt(planFilePath, planEffortLevel, planMaxFiles, outcome.Attempts)

		switch outcome.Status {
		case specLoopQuota:
			agent := planner
			if outcome.Stage == 2 {
				agent = critic
			}
			handleQuotaPause(outcome.Stage, agent.Label+": "+agent.Stage, outcome.Result, 1)
		case specLoopFailed:
			fatal("Falha na Etapa %d: %v", outcome.Stage, outcome.Err)
		case specLoopRejected:
			updateDemandStatus(demandFile, "SPEC_REVISION_REQUIRED", 0, totalTokens)
			recordRunTelemetryPlan(runID, stack.Name, demandFile, *maxAttempts, 0, totalTokens, "SPEC_REVISION_REQUIRED", specAbortNote(outcome.Attempts), planStats)
			printBanner("BLOQUEIO NA ETAPA 2 (CHALLENGE)",
				fmt.Sprintf("O CRITIC reprovou a especificação em %d tentativa(s). Consulte %s.", outcome.Attempts, specReviewPath))
			finish(exitSpecRejected)
		case specLoopApproved:
			logEvent("Especificação aprovada pelo CRITIC na tentativa %d", outcome.Attempts)
			fmt.Println("\n[OK] Especificação aprovada (SPEC_STATUS: APPROVED). Entrando no ciclo Make -> Verify -> Gate...")
		}
	}

	// =========================================================================
	// LOOP FECHADO: ETAPA 3 (MAKE) -> ETAPA 4 (VERIFY) -> ETAPA 5 (GATE)
	// =========================================================================
	var checksPassed bool
	if startStage > 2 {
		planStats = collectPlanTelemetryAt(planFilePath, planEffortLevel, planMaxFiles, 0)
	}
	for attempt := firstAttempt; attempt <= *maxAttempts; attempt++ {
		// ETAPA 3 — MAKE: MAKER (Contexto Limpo)
		if shouldRunStage(3, startStage, attempt, firstAttempt) {
			makerSkills := stageSkillWithUI(maker.Skill, *uiSkill, isUISkillRequired(), *noUI)
			makerBanner := fmt.Sprintf("Contexto Higienizado | Modelo: %s (%s)", maker.Model, maker.Bin)
			if makerSkills != "" {
				makerBanner = fmt.Sprintf("Skill: %s | %s", makerSkills, makerBanner)
				logEvent("Skills da Etapa 3 (MAKER): %s", makerSkills)
			}

			var res AgentResult
			action, err := reviewer.Review("E3", func(fb string) bool {
				printBanner(fmt.Sprintf("ETAPA 3: MAKE — MAKER (Tentativa %d/%d)", attempt, *maxAttempts), makerBanner)
				execPrompt := appendManualFeedback(withDatabaseContext(buildMakerPrompt(makerSkills, docsDir, attempt)+makerScopeInstruction(planEffortLevel)+forbiddenPathsInstruction("MAKER", forbiddenPaths), database), fb)

				bStart := time.Now()
				progress.StageStart("S3", attempt)
				res = runAgentStep(maker, execPrompt, *jsonMetrics, authMode, omni)
				recordEventTelemetry(runID, "S3", maker.Alias, res.Model, attempt, res.Stats, time.Since(bStart).Seconds())
				totalTokens.Add(res.Stats)
				if res.Quota || res.Err != nil {
					return false
				}
				reportTokens(maker, res.Stats)
				tracker.Finish("S3", time.Since(bStart), res.Stats)
				return true
			})
			if res.Quota {
				handleQuotaPause(3, maker.Label+": "+maker.Stage, res, attempt)
			}
			if res.Err != nil {
				fatal("Falha na Etapa 3 (MAKER): %v (verifique MC_MAKER_MODEL/MC_MAKER_BIN em .makercycle/config/models.env)", res.Err)
			}
			handleManualAction("E3", action, err, attempt, false, TokenStats{})
		}

		// ETAPA 4A & 4B — VERIFY
		if shouldRunStage(4, startStage, attempt, firstAttempt) {
			var verifyDur time.Duration // só o tempo de execução (a espera do revisor humano não conta)

			progress.StageStart("S4B", attempt)

			// ETAPA 4A — VERIFY: CHECK: Verificação Determinística
			action, err := reviewer.Review("E4A", func(string) bool {
				vStart := time.Now()
				printBanner(fmt.Sprintf("ETAPA 4A: VERIFY: CHECK (Tentativa %d/%d)", attempt, *maxAttempts),
					fmt.Sprintf("Runner Determinístico (%s)", stack.Name))
				checksPassed = runDeterministicChecks(stack)
				if len(forbiddenPaths) > 0 {
					changed, gitErr := gitChangedFiles()
					if gitErr != nil {
						msg := fmt.Sprintf("[AVISO] Não foi possível listar os arquivos alterados (%v); o AUDITOR e o GATEKEEPER seguem aplicando MC_FORBIDDEN_PATHS pelo contrato", gitErr)
						fmt.Println(msg)
						logEvent("%s", msg)
					} else if ok, fpErr := applyForbiddenPathsCheck(".makercycle/state/VERIFY_REPORT.md", forbiddenPaths, changed); fpErr != nil {
						msg := fmt.Sprintf("[AVISO] Falha na checagem de MC_FORBIDDEN_PATHS: %v", fpErr)
						fmt.Println(msg)
						logEvent("%s", msg)
					} else if !ok {
						checksPassed = false
						msg := "[BLOQUEIO] Arquivos em MC_FORBIDDEN_PATHS foram alterados (ver .makercycle/state/VERIFY_REPORT.md)"
						fmt.Println(msg)
						logEvent("%s", msg)
					}
				}
				verifyDur += time.Since(vStart)
				return true
			})
			handleManualAction("E4A", action, err, attempt, false, TokenStats{})
			if reviewer.Enabled {
				checksPassed = verifyReportPassed(".makercycle/state/VERIFY_REPORT.md", checksPassed) // vale a edição manual
			}

			// ETAPA 4B — VERIFY: HARDEN: AUDITOR
			var res AgentResult
			action, err = reviewer.Review("E4B", func(fb string) bool {
				printBanner(fmt.Sprintf("ETAPA 4B: VERIFY: HARDEN — AUDITOR (Tentativa %d/%d)", attempt, *maxAttempts),
					fmt.Sprintf("Skill: %s | Modelo: %s", auditor.Skill, auditor.Model))

				secPrompt := appendManualFeedback(buildAuditorPrompt(auditor.Skill)+auditorScopeInstruction(planEffortLevel)+forbiddenPathsInstruction("AUDITOR", forbiddenPaths), fb)
				secReportPath := ".makercycle/state/SECURITY_REPORT.md"
				var secModBefore time.Time
				if fi, statErr := os.Stat(secReportPath); statErr == nil {
					secModBefore = fi.ModTime()
				}
				sStart := time.Now()
				res = runAgentStep(auditor, secPrompt, *jsonMetrics, authMode, omni)
				recordEventTelemetry(runID, "S4B", auditor.Alias, res.Model, attempt, res.Stats, time.Since(sStart).Seconds())
				totalTokens.Add(res.Stats)
				verifyDur += time.Since(sStart)
				if res.Quota {
					return false
				}
				if res.Err != nil {
					fmt.Printf("[AVISO] AUDITOR (AppSec) retornou erro de processo: %v\n", res.Err)
					logEvent("AVISO: AUDITOR retornou erro de processo: %v", res.Err)
				}
				if secContent, readErr := readFile(secReportPath); readErr == nil {
					logBlock(".makercycle/state/SECURITY_REPORT.md (tentativa "+strconv.Itoa(attempt)+")", secContent)
				}
				if fi, statErr := os.Stat(secReportPath); statErr != nil {
					fmt.Printf("[AVISO] AUDITOR não gerou %s. A auditoria de segurança NÃO foi registrada (verifique permissões em MC_AUDITOR_ARGS).\n", secReportPath)
				} else if !secModBefore.IsZero() && !fi.ModTime().After(secModBefore) {
					fmt.Printf("[AVISO] AUDITOR não atualizou %s nesta tentativa; o relatório é de uma execução anterior.\n", secReportPath)
				}
				reportTokens(auditor, res.Stats)
				tracker.Finish("S4B", verifyDur, res.Stats)
				return true
			})
			if res.Quota {
				handleQuotaPause(4, auditor.Label+": "+auditor.Stage, res, attempt)
			}
			handleManualAction("E4B", action, err, attempt, false, TokenStats{})
		}

		// ETAPA 5 — GATE: GATEKEEPER
		if shouldRunStage(5, startStage, attempt, firstAttempt) {
			if startStage == 5 && attempt == firstAttempt {
				if content, err := readFile(".makercycle/state/VERIFY_REPORT.md"); err == nil {
					checksPassed = strings.Contains(content, "ALL_CHECKS_PASSED")
				}
			}

			gateSkills := stageSkillWithUI(gatekeeper.Skill, *uiSkill, isUISkillRequired(), *noUI)
			gateBanner := fmt.Sprintf("Modelo: %s (%s)", gatekeeper.Model, gatekeeper.Bin)
			if gateSkills != "" {
				gateBanner = fmt.Sprintf("Skill: %s | %s", gateSkills, gateBanner)
				logEvent("Skills da Etapa 5 (GATEKEEPER): %s", gateSkills)
			}
			printBanner(fmt.Sprintf("ETAPA 5: GATE — GATEKEEPER (Tentativa %d/%d)", attempt, *maxAttempts), gateBanner)

			if isHumanizerRequired() {
				logEvent("Humanizer ativo na Etapa 5 (HUMANIZER: REQUIRED)")
			}
			arbPrompt := withDatabaseContext(buildGatekeeperPrompt(gateSkills, attempt, *maxAttempts)+gatekeeperScopeInstruction(planEffortLevel)+forbiddenPathsInstruction("GATEKEEPER", forbiddenPaths)+humanizerGateInstruction(isHumanizerRequired(), humanizerSkillAvailable(humanizerSkillPath)), database)

			aStart := time.Now()
			progress.StageStart("S5", attempt)
			res := runAgentStep(gatekeeper, arbPrompt, *jsonMetrics, authMode, omni)
			recordEventTelemetry(runID, "S5", gatekeeper.Alias, res.Model, attempt, res.Stats, time.Since(aStart).Seconds())
			totalTokens.Add(res.Stats)
			if res.Quota {
				handleQuotaPause(5, gatekeeper.Label+": "+gatekeeper.Stage, res, attempt)
			}
			if res.Err != nil {
				fatal("Falha na Etapa 5 (GATEKEEPER): %v", res.Err)
			}
			reportTokens(gatekeeper, res.Stats)
			tracker.Finish("S5", time.Since(aStart), res.Stats)
			fmt.Printf("[TOKENS ACUMULADOS NO MAKERCYCLE] %s\n", totalTokens.Format())
			logEvent("TOKENS ACUMULADOS NO MAKERCYCLE: %s", totalTokens.Format())

			decisionContent, err := readFile(".makercycle/state/DECISION.md")
			if err != nil {
				fatal("Não foi possível ler .makercycle/state/DECISION.md: %v", err)
			}
			logBlock(".makercycle/state/DECISION.md (tentativa "+strconv.Itoa(attempt)+")", decisionContent)

			switch {
			case strings.Contains(decisionContent, "DECISION: APPROVE_MERGE"):
				clearResumeState(activeWorktree.MainPath(resumeEnvPath))
				activeWorktree.SetOutcome(worktreeApproved)
				updateDemandStatus(demandFile, "APPROVED", attempt, totalTokens)
				recordRunTelemetryPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, "APPROVED", "Testes, AppSec e Diff-Judge aprovados", planStats)
				printBanner("MAKERCYCLE CONCLUÍDO — APPROVE_MERGE",
					fmt.Sprintf("Aprovado em %d tentativa(s) | Gasto Total: %s", attempt, totalTokens.Format()))
				finish(0)

			case strings.Contains(decisionContent, "DECISION: AMEND_TEST"):
				updateDemandStatus(demandFile, "AMEND_TEST", attempt, totalTokens)
				recordRunTelemetryPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, "AMEND_TEST", "Erro detectado no teste da Etapa 1", planStats)
				printBanner("INTERVENÇÃO NECESSÁRIA — AMEND_TEST", "O GATEKEEPER identificou bug em um teste da Etapa 1. Revise .makercycle/state/DECISION.md.")
				finish(3)

			case strings.Contains(decisionContent, "DECISION: ESCALATE_PLANNER"):
				updateDemandStatus(demandFile, "ESCALATE_PLANNER", attempt, totalTokens)
				recordRunTelemetryPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, "ESCALATE_PLANNER", "Escalonado para revisão arquitetural", planStats)
				printBanner("CIRCUIT BREAKER — ESCALATE_PLANNER", "Falha estrutural ou limite atingido. Consulte .makercycle/state/DECISION.md.")
				finish(4)

			case strings.Contains(decisionContent, "DECISION: RETRY_EXECUTION"):
				if !checksPassed {
					fmt.Println("\n[LOOP] Testes falharam na Etapa 4A. Reiniciando Etapa 3 (Make) com contexto limpo...")
				} else {
					fmt.Println("\n[LOOP] Apontamento de segurança ou qualidade semântica. Reiniciando Etapa 3 (Make)...")
				}
				continue

			default:
				updateDemandStatus(demandFile, "UNKNOWN_VERDICT", attempt, totalTokens)
				recordRunTelemetryPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, "UNKNOWN_VERDICT", "Veredito não reconhecido", planStats)
				fatal("Veredito não reconhecido em .makercycle/state/DECISION.md.")
			}
		}
	}

	updateDemandStatus(demandFile, "CIRCUIT_BREAKER_TRIPPED", *maxAttempts, totalTokens)
	recordRunTelemetryPlan(runID, stack.Name, demandFile, *maxAttempts, *maxAttempts, totalTokens, "CIRCUIT_BREAKER_TRIPPED", "Limite máximo de tentativas excedido", planStats)
	printBanner("CIRCUIT BREAKER ACIONADO",
		fmt.Sprintf("Limite de %d tentativas atingido | Gasto Total: %s", *maxAttempts, totalTokens.Format()))
	progress.Finish(progressError, "CIRCUIT_BREAKER_TRIPPED")
	finish(1)
}

func runProjectSetup(reader *bufio.Reader, scout AgentBinding, defaultDocs string, jsonMetrics, manual bool) {
	var err error
	if manual {
		runner := manualScoutRunner(manualReviewer{Enabled: true, In: reader, Out: os.Stdout}, runScoutAgentWithFeedback)
		_, err = runProjectSetupWith(reader, scout, defaultDocs, jsonMetrics, runner, time.Now)
	} else {
		_, err = runProjectSetupWith(reader, scout, defaultDocs, jsonMetrics, runScoutAgent, time.Now)
	}
	if err != nil {
		if errors.Is(err, errManualAborted) {
			fmt.Println("[MANUAL] Execução abortada pelo usuário (ABORTED).")
			finish(exitManualAbort)
			return
		}
		fatal("%v", err)
	}
}

// referencesLine devolve a linha "- **Referências:**" da demanda (vazia quando não há referências).
func referencesLine(refs []string) string {
	if len(refs) == 0 {
		return ""
	}
	quoted := make([]string, len(refs))
	for i, r := range refs {
		quoted[i] = "`" + r + "`"
	}
	return "- **Referências:** " + strings.Join(quoted, ", ") + "\n"
}

func registerDemandInDocs(docsDir, stackName, task, modelsSummary, logName string, refs []string) string {
	demandsDir := filepath.Join(docsDir, "demands")
	_ = os.MkdirAll(demandsDir, 0755)

	datePrefix := time.Now().Format("2006-01-02")
	slug := slugify(task)
	fileName := fmt.Sprintf("%s-%s.md", datePrefix, slug)
	fullPath := filepath.Join(demandsDir, fileName)

	logLine := ""
	if logName != "" {
		logLine = fmt.Sprintf("- **Log de Execução:** [`%s`](../logs/%s)\n", logName, logName)
	}

	if _, err := os.Stat(fullPath); os.IsNotExist(err) {
		content := fmt.Sprintf(
			"# Demanda: %s\n\n"+
				"- **Data:** %s\n"+
				"- **Stack:** %s\n"+
				"- **Bindings:** `%s`\n"+
				"- **Status:** `IN_PROGRESS`\n"+
				"- **Tentativas:** `0`\n"+
				"- **Tokens Totais:** `0`\n"+
				"%s%s\n"+
				"## Descrição Original\n\n%s\n\n"+
				"## Plano & Critérios de Aceite\n\n*(Será preenchido automaticamente pelo PLANNER na Etapa 1)*\n",
			task, time.Now().Format("2006-01-02 15:04"), stackName, modelsSummary, logLine, referencesLine(refs), task,
		)
		_ = os.WriteFile(fullPath, []byte(content), 0644)
	} else if b, readErr := os.ReadFile(fullPath); readErr == nil {
		// Demanda já registrada (nova execução no mesmo dia): vincula também o log e as referências desta execução.
		existing := string(b)
		extra := ""
		if logLine != "" && !strings.Contains(existing, "(../logs/"+logName+")") {
			extra += logLine
		}
		var missing []string
		for _, r := range refs {
			if !strings.Contains(existing, "`"+r+"`") {
				missing = append(missing, r)
			}
		}
		extra += referencesLine(missing)
		if extra != "" {
			sep := ""
			if !strings.HasSuffix(existing, "\n") {
				sep = "\n"
			}
			_ = os.WriteFile(fullPath, append(b, []byte(sep+"\n"+extra)...), 0644)
		}
	}

	indexPath := filepath.Join(demandsDir, "INDEX.md")
	if _, err := os.Stat(indexPath); os.IsNotExist(err) {
		header := "# Índice de Demandas — makercycle\n\n| Data | Stack | Demanda | Arquivo | Status |\n| :--- | :--- | :--- | :--- | :--- |\n"
		_ = os.WriteFile(indexPath, []byte(header), 0644)
	}

	cleanTask := strings.ReplaceAll(task, "|", "-")
	row := fmt.Sprintf("| %s | %s | %s | [`%s`](%s) | `IN_PROGRESS` |\n",
		datePrefix, stackName, cleanTask, fileName, fileName)

	if f, err := os.OpenFile(indexPath, os.O_APPEND|os.O_WRONLY, 0644); err == nil {
		defer f.Close()
		_, _ = f.WriteString(row)
	}

	return filepath.ToSlash(fullPath)
}

func updateDemandStatus(demandPath, status string, attempts int, tokens TokenStats) {
	if demandPath == "" {
		return
	}
	updateIndexStatus(demandPath, status)
	b, err := os.ReadFile(demandPath)
	if err != nil {
		return
	}
	content := strings.Replace(string(b), "- **Status:** `IN_PROGRESS`", fmt.Sprintf("- **Status:** `%s`", status), 1)
	content = strings.Replace(content, "- **Tentativas:** `0`", fmt.Sprintf("- **Tentativas:** `%d`", attempts), 1)
	content = strings.Replace(content, "- **Tokens Totais:** `0`", fmt.Sprintf("- **Tokens Totais:** `%s`", tokens.Format()), 1)
	_ = os.WriteFile(demandPath, []byte(content), 0644)
}

// updateIndexStatus localiza no INDEX.md (mesma pasta demands/ da demanda) as linhas da demanda
// ainda marcadas como IN_PROGRESS e troca pelo novo status. Aceita links relativos ao índice
// ("(arquivo.md)") e o formato legado "(demands/arquivo.md)".
func updateIndexStatus(demandPath, status string) {
	if strings.TrimSpace(status) == "" {
		return
	}
	fileName := filepath.Base(demandPath)
	indexPath := filepath.Join(filepath.Dir(demandPath), "INDEX.md")
	b, err := os.ReadFile(indexPath)
	if err != nil {
		return
	}
	lines := strings.Split(string(b), "\n")
	changed := false
	for i, line := range lines {
		linked := strings.Contains(line, "("+fileName+")") || strings.Contains(line, "(demands/"+fileName+")")
		if linked && strings.Contains(line, "`IN_PROGRESS`") {
			lines[i] = strings.Replace(line, "`IN_PROGRESS`", fmt.Sprintf("`%s`", status), 1)
			changed = true
		}
	}
	if changed {
		_ = os.WriteFile(indexPath, []byte(strings.Join(lines, "\n")), 0644)
	}
}

func runDeterministicChecks(stack StackConfig) bool {
	var report strings.Builder
	allPassed := true

	commands := []struct {
		label string
		cmd   string
	}{
		{"Suíte de Testes", stack.TestCmd},
		{"Verificação de Tipos / Vet", stack.TypeCmd},
		{"Linter", stack.LintCmd},
	}

	for _, c := range commands {
		if strings.TrimSpace(c.cmd) == "" {
			continue
		}
		fmt.Printf("\n> Executando %s: %s\n", c.label, c.cmd)
		logEvent("ETAPA 4A: executando %s: %s", c.label, c.cmd)
		var output string
		var err error
		holdIfInterrupted()
		t0 := time.Now()
		withSpinner(fmt.Sprintf("ETAPA 4A: VERIFY: CHECK | %s", c.cmd), func() {
			output, err = runShellCommand(c.cmd)
		})
		fmt.Print(output)
		status := "PASSED"
		if err != nil {
			status = "FAILED"
			allPassed = false
		}
		logBlock(fmt.Sprintf("ETAPA 4A — %s (%s) — %s [%s]", c.label, c.cmd, status, formatElapsed(time.Since(t0))), output)
		report.WriteString(fmt.Sprintf("## %s (`%s`) — %s\n\n```text\n%s\n```\n\n", c.label, c.cmd, status, output))
	}

	header := fmt.Sprintf("# Relatório de Verificação Determinística (Etapa 4A)\n\nALL_CHECKS_PASSED: %v\nStack: %s\nTimestamp: %s\n\n",
		allPassed, stack.Name, time.Now().Format(time.RFC3339))

	_ = os.WriteFile(".makercycle/state/VERIFY_REPORT.md", []byte(header+report.String()), 0644)
	logEvent("ETAPA 4A: ALL_CHECKS_PASSED=%v", allPassed)
	return allPassed
}

func agentLabel(a AgentBinding) string {
	stage := a.Label
	if a.Stage != "" {
		stage = a.Label + ": " + a.Stage
	}
	return fmt.Sprintf("%s — %s | %s", stage, a.Alias, a.Model)
}

// runAgent executa o agente preservando a assinatura legada (utilizada no setup da Etapa 0 e testes legados).
func runAgent(agent AgentBinding, prompt string, tryJSON bool) (TokenStats, error) {
	mode, err := resolveAuthMode(os.Getenv("MC_AUTH_MODE"))
	if err != nil {
		mode = authModeAPIKey
	}
	res := runAgentStep(agent, prompt, tryJSON, mode, loadOmniRouteConfig(os.Getenv))
	return res.Stats, res.Err
}

// runAgentStep executa uma etapa de agente com telemetria, fallback OmniRoute e registro limpo de logs.
func runAgentStep(agent AgentBinding, prompt string, tryJSON bool, authMode string, omni OmniRouteConfig) AgentResult {
	runner := func(a AgentBinding, env []string, p string, tj bool) (TokenStats, string, error) {
		label := agentLabel(a)
		start := time.Now()
		logBlock("PROMPT ENVIADO — "+label, p)
		stats, text, err := runAgentCore(a, label, p, tj, env)
		logBlock("RESPOSTA RECEBIDA — "+label, text)
		logEvent("%s concluído em %s (erro: %v)", label, formatElapsed(time.Since(start)), err)
		return stats, text, err
	}
	holdIfInterrupted()
	res := runAgentWithFallback(agent, prompt, tryJSON, authMode, omni, os.Environ(), runner, yellowWriter(os.Stdout))
	holdIfInterrupted()
	return res
}

func runAgentCore(agent AgentBinding, label, prompt string, tryJSON bool, env []string) (TokenStats, string, error) {
	if env == nil {
		// Nunca deixar o subprocesso herdar o ambiente cru: aplica a mesma montagem de autenticação.
		env = agentEnvFromProcess()
	}
	baseArgs := []string{}
	if strings.TrimSpace(agent.Model) != "" {
		baseArgs = append(baseArgs, "--model", agent.Model)
	}
	baseArgs = append(baseArgs, strings.Fields(agent.Args)...)
	baseArgs = append(baseArgs, "-p", prompt)

	// A saída do agente é sempre capturada (nunca transmitida ao vivo) enquanto o spinner redesenha a linha;
	// ela só é impressa depois que o spinner limpa a linha.
	run := func(args []string) (out string, err error) {
		withSpinner(label, func() { out, err = execCaptureEnv(agent.Bin, args, env) })
		return out, err
	}

	if tryJSON {
		jsonArgs := append(append([]string{}, baseArgs...), "--output-format", "json")
		rawOut, err := run(jsonArgs)
		if err == nil {
			// Comando executou com sucesso: NUNCA reexecutar (evita trabalho duplicado e efeitos colaterais).
			text, stats, hasUsage, ok := parseJSONUsage(rawOut)
			if !ok || text == "" {
				text = rawOut
			}
			fmt.Println(text)
			if !ok || !hasUsage {
				stats = extractOrEstimateTokens(prompt, text)
			}
			return stats, text, nil
		}
		if !isUnsupportedFlagError(rawOut) {
			// Falha real do agente (não é incompatibilidade de flag): não reexecutar.
			fmt.Print(rawOut)
			return extractOrEstimateTokens(prompt, rawOut), rawOut, err
		}
		// Flag --output-format não suportada pelo binário: fallback único para modo texto.
		logEvent("%s: --output-format não suportado; fallback único para modo texto", label)
	}

	rawOut, err := run(baseArgs)
	fmt.Print(rawOut)
	return extractOrEstimateTokens(prompt, rawOut), rawOut, err
}

var unsupportedFlagRe = regexp.MustCompile(`(?i)(unknown|unrecognized|invalid|unexpected)\s+(option|flag|argument)|flag provided but not defined|no such option`)

func isUnsupportedFlagError(output string) bool {
	return unsupportedFlagRe.MatchString(output)
}

// execCaptureEnv executa o comando capturando stdout+stderr (sem escrever no console), permitindo passar variáveis de ambiente customizadas.
func execCaptureEnv(bin string, args, env []string) (string, error) {
	cmd := exec.Command(bin, args...)
	if env != nil {
		cmd.Env = env
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

// execCapture executa o comando capturando stdout+stderr (sem escrever no console).
func execCapture(bin string, args []string) (string, error) {
	return execCaptureEnv(bin, args, agentEnvFromProcess())
}

// agentEnvFromProcess monta o ambiente do subprocesso a partir de os.Environ() (já com models.env/project.env carregados)
// usando o modo de autenticação configurado.
func agentEnvFromProcess() []string {
	mode, err := resolveAuthMode(os.Getenv("MC_AUTH_MODE"))
	if err != nil {
		mode = authModeAPIKey
	}
	return buildAgentEnv(os.Environ(), mode, loadOmniRouteConfig(os.Getenv), false)
}

func parseJSONUsage(raw string) (text string, stats TokenStats, hasUsage bool, ok bool) {
	var candidatePayload map[string]any
	var firstValidPayload map[string]any

	targetKeys := []string{"result", "response", "content", "text", "message", "usage", "usageMetadata"}

	for i := 0; i < len(raw); i++ {
		if raw[i] != '{' {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(raw[i:]))
		var obj map[string]any
		if err := dec.Decode(&obj); err != nil {
			continue
		}
		hasKey := false
		for _, k := range targetKeys {
			if _, exists := obj[k]; exists {
				hasKey = true
				break
			}
		}
		if hasKey {
			candidatePayload = obj
			break
		}
		if firstValidPayload == nil {
			firstValidPayload = obj
		}
		if offset := dec.InputOffset(); offset > 0 {
			i += int(offset) - 1
		}
	}

	payload := candidatePayload
	if payload == nil {
		payload = firstValidPayload
	}
	if payload == nil {
		return "", TokenStats{}, false, false
	}

	for _, key := range []string{"result", "response", "content", "text", "message"} {
		if v, isStr := payload[key].(string); isStr && v != "" {
			text = v
			break
		}
	}

	usage, isMap := payload["usage"].(map[string]any)
	if !isMap {
		usage, isMap = payload["usageMetadata"].(map[string]any)
	}
	if isMap {
		stats.Input = intFromMap(usage, "input_tokens", "prompt_tokens", "promptTokenCount")
		stats.Output = intFromMap(usage, "output_tokens", "completion_tokens", "candidatesTokenCount")
		// Claude CLI reporta o prompt em cache à parte; somá-lo reflete o consumo total de entrada.
		stats.Input += intFromMap(usage, "cache_creation_input_tokens") + intFromMap(usage, "cache_read_input_tokens")
		stats.Total = intFromMap(usage, "total_tokens", "totalTokenCount")
		if stats.Total == 0 {
			stats.Total = stats.Input + stats.Output
		}
		hasUsage = stats.Total > 0
	}

	return text, stats, hasUsage, true
}

func intFromMap(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if val, ok := m[k].(float64); ok {
			return int(val)
		}
	}
	return 0
}

var (
	tokenInRe  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_])(?:input|prompt)[_\s-]*tokens["'\s:=]+(\d{1,3}(?:,\d{3})+|\d+)`)
	tokenOutRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_])(?:output|completion|candidates)[_\s-]*tokens["'\s:=]+(\d{1,3}(?:,\d{3})+|\d+)`)
)

func extractOrEstimateTokens(prompt, output string) TokenStats {
	mIn := tokenInRe.FindStringSubmatch(output)
	mOut := tokenOutRe.FindStringSubmatch(output)
	if mIn != nil && mOut != nil {
		inVal, errIn := strconv.Atoi(strings.ReplaceAll(mIn[1], ",", ""))
		outVal, errOut := strconv.Atoi(strings.ReplaceAll(mOut[1], ",", ""))
		if errIn == nil && errOut == nil {
			return TokenStats{Input: inVal, Output: outVal, Total: inVal + outVal, Estimated: false}
		}
	}

	estIn := (len(prompt) / 4) + 1200
	estOut := len(output) / 4
	return TokenStats{
		Input:     estIn,
		Output:    estOut,
		Total:     estIn + estOut,
		Estimated: true,
	}
}

func runShellCommand(command string) (string, error) {
	cmd := exec.Command("sh", "-c", command)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

const (
	telemetryDir   = ".makercycle/telemetry"
	runsCSVPath    = telemetryDir + "/runs.csv"
	eventsCSVPath  = telemetryDir + "/events.csv"
	noDemandMarker = "(via .makercycle/state/PLAN.md)"
)

var (
	// runsCSVRequiredColumns são as 11 colunas legadas de runs.csv (nome e posição fixos).
	runsCSVRequiredColumns = []string{"RunID", "Timestamp", "Stack", "DemandFile", "MaxAttempts", "TotalAttempts",
		"TotalTokensIn", "TotalTokensOut", "TotalTokens", "FinalStatus", "Note"}
	// runsCSVHeader acrescenta NO FIM as colunas estruturais do plano (PRD 1 v2.2, P5).
	runsCSVHeader = append(append([]string{}, runsCSVRequiredColumns...),
		"PlanEffort", "PlanTasks", "PlanTasksOverLimit", "SpecRounds")
	eventsCSVHeader = []string{"RunID", "Timestamp", "Stage", "Agent", "Model", "Attempt",
		"TokensIn", "TokensOut", "TotalTokens", "DurationSeconds"}
)

// newRunID gera o identificador único da execução corrente (timestamp em nanossegundos).
func newRunID() string {
	return strconv.FormatInt(time.Now().UnixNano(), 10)
}

// appendCSVRecord acrescenta uma linha ao CSV em path (usando encoding/csv para o escape correto),
// criando o diretório e escrevendo o cabeçalho quando o arquivo ainda não existe ou está vazio.
func appendCSVRecord(path string, header, record []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	if fi, statErr := f.Stat(); statErr == nil && fi.Size() == 0 {
		_ = w.Write(header)
	}
	_ = w.Write(record)
	w.Flush()
	if err := w.Error(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// migrateCSVHeader atualiza o cabeçalho de um CSV antigo quando ele é prefixo estrito de header:
// grava o cabeçalho novo e completa cada linha antiga com células vazias. Arquivo ausente, vazio,
// já atual, maior ou com cabeçalho incompatível não é alterado; CSV malformado devolve erro sem alteração.
func migrateCSVHeader(path string, header []string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	_ = f.Close()
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if len(rows) == 0 {
		return nil
	}
	current := rows[0]
	if len(current) >= len(header) {
		return nil
	}
	for i, name := range current {
		if name != header[i] {
			return nil
		}
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(header)
	for _, row := range rows[1:] {
		padded := append([]string{}, row...)
		for len(padded) < len(header) {
			padded = append(padded, "")
		}
		_ = w.Write(padded)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return writeFileAtomic(path, buf.Bytes(), 0644)
}

// recordRunTelemetry registra uma execução sem telemetria de plano (ex.: -setup): as colunas do plano ficam vazias.
func recordRunTelemetry(runID string, stack, demandFile string, maxAttempts, attempts int, tokens TokenStats, status, note string) {
	recordRunTelemetryPlan(runID, stack, demandFile, maxAttempts, attempts, tokens, status, note, planTelemetry{})
}

// recordRunTelemetryPlan registra em .makercycle/telemetry/runs.csv o consolidado de uma execução do MakerCycle
// (uma linha por demanda completa), com as métricas estruturais do plano. Falhas de escrita não interrompem o MakerCycle.
func recordRunTelemetryPlan(runID, stack, demandFile string, maxAttempts, attempts int, tokens TokenStats, status, note string, plan planTelemetry) {
	if experimentHook != nil {
		experimentHook(status, tokens, plan)
	}
	if demandFile == "" {
		demandFile = noDemandMarker
	}
	record := []string{
		runID, time.Now().Format(time.RFC3339), stack, demandFile,
		strconv.Itoa(maxAttempts), strconv.Itoa(attempts),
		strconv.Itoa(tokens.Input), strconv.Itoa(tokens.Output), strconv.Itoa(tokens.Total),
		status, note,
	}
	record = append(record, plan.csvFields()...)
	runsPath, eventsPath := activeWorktree.MainPath(runsCSVPath), activeWorktree.MainPath(eventsCSVPath)
	if err := migrateCSVHeader(runsPath, runsCSVHeader); err != nil {
		msg := fmt.Sprintf("[AVISO] Falha ao migrar %s: %v", runsPath, err)
		fmt.Println(msg)
		logEvent("%s", msg)
	}
	if err := appendCSVRecord(runsPath, runsCSVHeader, record); err != nil {
		msg := fmt.Sprintf("[AVISO] Falha ao gravar %s: %v", runsPath, err)
		fmt.Println(msg)
		logEvent("%s", msg)
		return
	}
	refreshTelemetryMarkdown(os.Stdout, runsPath, eventsPath, activeWorktree.MainPath(telemetryMDPath))
}

// recordEventTelemetry registra em .makercycle/telemetry/events.csv uma linha por etapa/agente executado.
// duration é o tempo de execução da etapa, em segundos.
func recordEventTelemetry(runID, stage, agent, model string, attempt int, tokens TokenStats, duration float64) {
	record := []string{
		runID, time.Now().Format(time.RFC3339), stage, agent, model, strconv.Itoa(attempt),
		strconv.Itoa(tokens.Input), strconv.Itoa(tokens.Output), strconv.Itoa(tokens.Total),
		strconv.FormatFloat(duration, 'f', 3, 64),
	}
	eventsPath := activeWorktree.MainPath(eventsCSVPath)
	if err := appendCSVRecord(eventsPath, eventsCSVHeader, record); err != nil {
		fmt.Printf("[AVISO] Falha ao gravar %s: %v\n", eventsPath, err)
	}
}

func loadEnvFile(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
		if os.Getenv(key) == "" {
			_ = os.Setenv(key, val)
		}
	}
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return fallback
}

func slugify(s string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteRune('-')
			lastDash = true
		}
	}
	res := strings.Trim(b.String(), "-")
	if runes := []rune(res); len(runes) > 45 {
		res = strings.Trim(string(runes[:45]), "-")
	}
	if res == "" {
		return "demanda"
	}
	return res
}

func readFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func printBanner(title, subtitle string) {
	fmt.Printf("\n==============================================================================\n")
	fmt.Printf(" %s\n %s\n", title, subtitle)
	fmt.Printf("==============================================================================\n")
	logEvent("BANNER: %s | %s", title, strings.ReplaceAll(subtitle, "\n", " / "))
}

func fatal(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintf(os.Stderr, "\n[ERRO FATAL] %s\n", msg)
	logEvent("ERRO FATAL: %s", msg)
	finish(1)
}

var (
	finishMu    sync.Mutex
	interrupted atomic.Bool // SIGINT/SIGTERM numa execução isolada
)

// holdIfInterrupted segura o fluxo principal enquanto o tratamento do sinal encerra o processo, para
// que nenhum agente ou comando seja lançado na main depois que o worktree for fechado.
func holdIfInterrupted() {
	if interrupted.Load() {
		select {}
	}
}

// finish registra o código de saída, informa o caminho do log e encerra o processo.
//
// Antes de sair, fecha o PROGRESS.json pelo código (finishActiveProgress). Por isso o tracker do ciclo
// já não é o `tracker := newStageTracker(os.Stdout)` do SCAN (-init/-setup, sem progresso): em main()
// ele nasce com newStageTrackerWithProgress e repassa cada etapa concluída ao reporter.
func finish(code int) {
	finishMu.Lock() // nunca destravado: o sinal e o fluxo principal podem chegar juntos, e o processo termina aqui
	finishActiveProgress(code)
	activeWorktree.Close(os.Stdout)
	if runLog != nil {
		logEvent("Código de saída final: %d", code)
		fmt.Printf("\n[LOG] Registro completo salvo em: %s\n", runLog.Path)
		runLog.Close()
		runLog = nil
	}
	os.Exit(code)
}

func reportTokens(a AgentBinding, s TokenStats) {
	fmt.Printf("[TOKENS %s - %s] %s\n", a.Label, a.Alias, s.Format())
	logEvent("TOKENS %s - %s: %s", a.Label, a.Alias, s.Format())
}

// ----------------------------------------------------------------------------
// Estrutura de pastas e log de execução
// ----------------------------------------------------------------------------

// stringList é um flag repetível (-ref a -ref b).
type stringList []string

func (l *stringList) String() string { return strings.Join(*l, ",") }

func (l *stringList) Set(v string) error {
	*l = append(*l, v)
	return nil
}

// resolveReferences valida os arquivos passados em -ref. Cada item é aceito como caminho direto
// (relativo ao diretório atual ou absoluto) ou, se não existir, como nome dentro de
// <docsDir>/references/. Retorna os caminhos normalizados (separador "/"), sem duplicatas.
func resolveReferences(refs []string, docsDir string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range refs {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			return nil, fmt.Errorf("-ref não pode ser vazio")
		}
		candidates := []string{filepath.Clean(ref)}
		if !filepath.IsAbs(ref) {
			candidates = append(candidates, filepath.Join(docsDir, "references", ref))
		}
		found := ""
		for _, c := range candidates {
			if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
				found = filepath.ToSlash(c)
				break
			}
		}
		if found == "" {
			return nil, fmt.Errorf("arquivo de referência não encontrado: %s (procurado em: %s)", ref, strings.Join(candidates, ", "))
		}
		if !seen[found] {
			seen[found] = true
			out = append(out, found)
		}
	}
	return out, nil
}

// referencesPrompt monta o trecho do prompt do PLANNER que aponta para os arquivos de referência.
func referencesPrompt(refs []string) string {
	if len(refs) == 0 {
		return ""
	}
	at := make([]string, len(refs))
	for i, r := range refs {
		at[i] = "@" + r
	}
	return " Material de referência (leia integralmente antes de planejar e respeite-o no PLAN.md e nos testes): " + strings.Join(at, ", ") + "."
}

// ensureMakerCycleDirs cria .makercycle/{agents,config,state,telemetry}.
func ensureMakerCycleDirs() error {
	for _, sub := range []string{"agents", "config", "state", "telemetry"} {
		if err := os.MkdirAll(filepath.Join(".makercycle", sub), 0755); err != nil {
			return err
		}
	}
	return nil
}

// ensureDocsDirs cria <docs>/demands, <docs>/logs e <docs>/references (com .gitkeep).
func ensureDocsDirs(docsDir string) error {
	for _, sub := range []string{"demands", "logs", "references"} {
		if err := os.MkdirAll(filepath.Join(docsDir, sub), 0755); err != nil {
			return err
		}
	}
	keep := filepath.Join(docsDir, "references", ".gitkeep")
	if _, err := os.Stat(keep); os.IsNotExist(err) {
		return os.WriteFile(keep, nil, 0644)
	}
	return nil
}

const docsStructureMarker = "## Estrutura de Documentação do makercycle"

// ensureDocsStructureSection acrescenta ao PROJECT_CONTEXT.md a descrição da estrutura de pastas (idempotente).
func ensureDocsStructureSection(contextPath, docsDir string) error {
	b, err := os.ReadFile(contextPath)
	if err != nil {
		return err
	}
	if strings.Contains(string(b), docsStructureMarker) {
		return nil
	}
	section := fmt.Sprintf("\n%s\n\n"+
		"- `%s/PROJECT_CONTEXT.md` — contexto do projeto (este arquivo).\n"+
		"- `%s/demands/INDEX.md` — índice das demandas (`| Data | Stack | Demanda | Arquivo | Status |`).\n"+
		"- `%s/demands/` — um arquivo `AAAA-MM-DD-<slug>.md` por demanda (descrição, plano, status, tentativas e tokens).\n"+
		"- `%s/references/` — material de referência do projeto (specs, links, artigos).\n"+
		"- `%s/logs/` — um log completo por execução: `AAAA-MM-DD_HHMMSS-<slug>.log` (com demanda) ou `AAAA-MM-DD_HHMMSS-stage<N>.log` (sem demanda). "+
		"Cada demanda aponta para o seu log no campo **Log de Execução**.\n",
		docsStructureMarker, docsDir, docsDir, docsDir, docsDir, docsDir)
	sep := ""
	if !strings.HasSuffix(string(b), "\n") {
		sep = "\n"
	}
	return os.WriteFile(contextPath, append(b, []byte(sep+section)...), 0644)
}

type RunLog struct {
	mu   sync.Mutex
	f    *os.File
	Path string // caminho de exibição (barras normais)
	Name string // nome do arquivo
}

var runLog *RunLog

// initRunLog cria <docs>/logs/ e o arquivo AAAA-MM-DD_HHMMSS-<suffix>.log desta execução.
func initRunLog(docsDir, suffix string) (*RunLog, error) {
	logsDir := filepath.Join(docsDir, "logs")
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		return nil, err
	}
	name := fmt.Sprintf("%s-%s.log", time.Now().Format("2006-01-02_150405"), suffix)
	path := filepath.Join(logsDir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	return &RunLog{f: f, Path: filepath.ToSlash(path), Name: name}, nil
}

func startRunLog(docsDir, suffix string) {
	l, err := initRunLog(docsDir, suffix)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[AVISO] Não foi possível criar o log de execução: %v\n", err)
		return
	}
	runLog = l
	fmt.Printf("[LOG] Registro completo salvo em: %s\n", l.Path)
}

// ansiRe casa sequências de escape ANSI (cores, cursor, limpeza de linha) emitidas por subprocessos como o npx.
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

func (l *RunLog) write(s string) {
	if l == nil {
		return
	}
	s = ansiRe.ReplaceAllString(s, "")
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.f.WriteString(s)
}

func (l *RunLog) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.f.Sync()
	_ = l.f.Close()
}

func stamp() string { return time.Now().Format("15:04:05") }

// logEvent grava uma linha com timestamp [HH:MM:SS] (no-op se não houver log ativo).
func logEvent(format string, args ...any) {
	runLog.write(fmt.Sprintf("[%s] %s\n", stamp(), fmt.Sprintf(format, args...)))
}

// logBlock grava um bloco delimitado com o conteúdo integral (sem cortes).
func logBlock(title, content string) {
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	runLog.write(fmt.Sprintf("[%s] ----- INÍCIO: %s -----\n%s[%s] ----- FIM: %s -----\n", stamp(), title, content, stamp(), title))
}

func describeBinding(a AgentBinding) string {
	return fmt.Sprintf("%s (%s) bin=%q modelo=%q skill=%q args=%q", a.Label, a.Alias, a.Bin, a.Model, a.Skill, a.Args)
}

func buildRunHeader(stack StackConfig, agents []AgentBinding, task, demandFile string, startStage, maxAttempts int, docsDir string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Data/Hora: %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(&b, "Stack: %s\n", stack.Name)
	fmt.Fprintf(&b, "Comando de testes: %s\nComando de tipos/vet: %s\nComando de linter: %s\n", stack.TestCmd, stack.TypeCmd, stack.LintCmd)
	fmt.Fprintf(&b, "Etapa inicial: %d | Max tentativas: %d | Docs: %s/\n", startStage, maxAttempts, docsDir)
	b.WriteString("Bindings:\n")
	for _, a := range agents {
		fmt.Fprintf(&b, "  - %s\n", describeBinding(a))
	}
	if task == "" {
		task = "(sem demanda)"
	}
	fmt.Fprintf(&b, "Demanda: %s\n", task)
	if demandFile != "" {
		fmt.Fprintf(&b, "Arquivo da demanda: %s\n", demandFile)
	}
	return b.String()
}

// ----------------------------------------------------------------------------
// Spinner de progresso
// ----------------------------------------------------------------------------

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func formatElapsed(d time.Duration) string {
	secs := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", secs/60, secs%60)
}

// withSpinner executa fn exibindo um spinner no stdout (apenas em TTY; fora dele imprime uma linha estática).
// O spinner escreve somente no console: nunca toca no arquivo de log nem na captura do comando.
func withSpinner(label string, fn func()) {
	withSpinnerTo(os.Stdout, isTerminal(os.Stdout), label, fn)
}

func withSpinnerTo(w io.Writer, tty bool, label string, fn func()) {
	if !tty {
		fmt.Fprintf(w, "[AGUARDE] [%s] Processando...\n", label)
		fn()
		return
	}

	start := time.Now()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		i := 0
		draw := func() {
			fmt.Fprintf(w, "\r\033[K%s [%s] Processando... (%s)", spinnerFrames[i%len(spinnerFrames)], label, formatElapsed(time.Since(start)))
			i++
		}
		draw()
		for {
			select {
			case <-stop:
				fmt.Fprint(w, "\r\033[K")
				return
			case <-ticker.C:
				draw()
			}
		}
	}()
	defer func() {
		close(stop)
		<-done
	}()
	fn()
}

// ----------------------------------------------------------------------------
// Etapa inicial (-stage)
// ----------------------------------------------------------------------------

// resolveStage valida a Etapa inicial informada em -stage (1 a 5).
func resolveStage(v int) (int, error) {
	if v < 1 || v > 5 {
		return 0, fmt.Errorf("etapa inicial inválida: %d (use 1 a 5)", v)
	}
	return v, nil
}

// ----------------------------------------------------------------------------
// -init: binários, skills e estrutura de pastas
// ----------------------------------------------------------------------------

type BinStatus struct {
	Name  string
	Path  string
	Found bool
}

// checkBinaries verifica a disponibilidade de cada binário (sem duplicatas, na ordem informada).
func checkBinaries(names []string, lookPath func(string) (string, error)) []BinStatus {
	seen := map[string]bool{}
	var res []BinStatus
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		path, err := lookPath(n)
		res = append(res, BinStatus{Name: n, Path: path, Found: err == nil})
	}
	return res
}

var skillEnvRe = regexp.MustCompile(`^MC_[A-Z0-9]+_SKILL$`)

// collectConfiguredSkills retorna as skills únicas (ordenadas) definidas em variáveis MC_*_SKILL.
func collectConfiguredSkills(environ []string) []string {
	seen := map[string]bool{}
	var skills []string
	for _, kv := range environ {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) != 2 || !skillEnvRe.MatchString(parts[0]) {
			continue
		}
		for _, v := range splitSkills(parts[1]) {
			if seen[v] {
				continue
			}
			seen[v] = true
			skills = append(skills, v)
		}
	}
	sort.Strings(skills)
	return skills
}

// skillShortName extrai o nome da skill de um identificador "dono/repositório[@versão]".
func skillShortName(id string) string {
	id = strings.TrimSpace(id)
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	if i := strings.Index(id, "@"); i >= 0 {
		id = id[:i]
	}
	return strings.TrimSuffix(id, ".git")
}

// skillSearchRoots lista as pastas onde uma skill pode estar instalada (locais e globais).
func skillSearchRoots(baseDir, home string) []string {
	roots := []string{filepath.Join(baseDir, "skills"), filepath.Join(baseDir, ".agents", "skills")}
	if home != "" {
		roots = append(roots, filepath.Join(home, ".claude", "skills"), filepath.Join(home, ".antigravity", "skills"))
	}
	return roots
}

// skillAliases mapeia o nome curto de uma skill configurada para o nome com que o
// `npx skills add` a registra/instala (a pasta ou a chave do lock diferem do nome do repositório).
var skillAliases = map[string]string{
	"security-audit-skill":    "security-audit",
	"superpowers":             "writing-plans",
	"elephant-goldfish-model": "egm-review",
}

// skillInstalled considera a skill presente se existir uma pasta com o seu nome (ou alias) em alguma
// raiz, ou se algum lock registrar o identificador como origem ou o nome (ou alias) como chave.
// lockPaths aceita vários arquivos separados por os.PathListSeparator
// (ex.: skills-lock.json local e ~/.agents/.skill-lock.json global).
func skillInstalled(skill string, roots []string, lockPaths string) bool {
	name := skillShortName(skill)
	if name == "" {
		return false
	}
	names := []string{name}
	if alias, ok := skillAliases[strings.ToLower(name)]; ok {
		names = append(names, alias)
	}
	for _, r := range roots {
		for _, n := range names {
			if fi, err := os.Stat(filepath.Join(r, n)); err == nil && fi.IsDir() {
				return true
			}
		}
	}
	for _, lockPath := range filepath.SplitList(lockPaths) {
		b, err := os.ReadFile(lockPath)
		if err != nil {
			continue
		}
		var lock struct {
			Skills map[string]struct {
				Source string `json:"source"`
			} `json:"skills"`
		}
		if json.Unmarshal(b, &lock) != nil {
			continue
		}
		for k, v := range lock.Skills {
			if strings.EqualFold(v.Source, skill) {
				return true
			}
			for _, n := range names {
				if strings.EqualFold(k, n) {
					return true
				}
			}
		}
	}
	return false
}

func missingSkills(skills, roots []string, lockPath string) []string {
	var missing []string
	for _, sk := range skills {
		if !skillInstalled(sk, roots, lockPath) {
			missing = append(missing, sk)
		}
	}
	return missing
}

type SkillResult struct {
	Skill  string
	Action string // "presente", "instalada" ou "falha"
	Output string
	Err    error
}

// ensureSkills instala (via install) as skills ausentes, ou todas quando force=true.
func ensureSkills(skills, roots []string, lockPath string, force bool, install func(string) (string, error)) []SkillResult {
	var res []SkillResult
	for _, sk := range skills {
		if !force && skillInstalled(sk, roots, lockPath) {
			res = append(res, SkillResult{Skill: sk, Action: "presente"})
			continue
		}
		out, err := install(sk)
		r := SkillResult{Skill: sk, Action: "instalada", Output: out, Err: err}
		if err != nil {
			r.Action = "falha"
		}
		res = append(res, r)
	}
	return res
}

func skillInstallArgs(skill string) []string {
	return []string{"skills", "add", skill, "-g", "-y"}
}

// stageSkills devolve as skills realmente necessárias a partir da etapa inicial.
func stageSkills(startStage int, planner, critic, auditor AgentBinding) []string {
	var list []string
	if startStage <= 1 {
		list = append(list, planner.Skill)
	}
	if startStage <= 2 {
		list = append(list, critic.Skill)
	}
	list = append(list, auditor.Skill)
	seen := map[string]bool{}
	var out []string
	for _, sk := range list {
		sk = strings.TrimSpace(sk)
		if sk != "" && !seen[sk] {
			seen[sk] = true
			out = append(out, sk)
		}
	}
	return out
}

func currentSkillRoots() ([]string, string) {
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	locks := "skills-lock.json"
	if home != "" {
		locks += string(os.PathListSeparator) + filepath.Join(home, ".agents", ".skill-lock.json")
	}
	return skillSearchRoots(cwd, home), locks
}

// preflightSkills avisa (sem bloquear) se alguma skill configurada não está instalada.
func preflightSkills(skills []string) {
	roots, lock := currentSkillRoots()
	missing := missingSkills(skills, roots, lock)
	if len(missing) == 0 {
		return
	}
	msg := fmt.Sprintf("Skills configuradas e não instaladas: %s. Rode `./makercycle -init` para instalá-las.", strings.Join(missing, ", "))
	fmt.Printf("\n[AVISO] %s\n", msg)
	logEvent("AVISO (pre-flight): %s", msg)
}
