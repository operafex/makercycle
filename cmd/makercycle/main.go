package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/operafex/makercycle"
	"github.com/operafex/makercycle/internal/agentskills"
	"github.com/operafex/makercycle/internal/assets"
	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/knowledge"
	"github.com/operafex/makercycle/internal/manualreview"
	"github.com/operafex/makercycle/internal/planning"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/runlog"
	"github.com/operafex/makercycle/internal/setupflow"
	"github.com/operafex/makercycle/internal/telemetry"
)

// activeWorktree é o worktree da execução em curso (nil = sem isolamento).
var activeWorktree *cycle.WorktreeSession

func main() {
	runID := telemetry.NewRunID()

	if err := projectsetup.LoadEnvLayers(projectsetup.EnvLayerPaths); err != nil {
		fmt.Printf("[AVISO] %v\n", err)
	}
	setupflow.PrintEnvKeyWarnings(os.Stdout)

	setupMode := flag.Bool("setup", false, "Etapa 0 (Scan): analisa projeto existente e mapeia documentação")
	taskFlag := flag.String("task", "", "Descrição da nova demanda (salva automaticamente em /docs/demands/)")
	demandFlag := flag.String("demand", "", "Arquivo de demanda existente em <docsDir>/demands/ (ex.: 2026-11-17-x.md)")
	resumeFlag := flag.Bool("resume", false, "Retoma a execução interrompida a partir de .makercycle/state/RESUME.env")
	initMode := flag.Bool("init", false, "Inicializa o projeto: templates embutidos, models.env (herda da home), .gitignore, stack, skills e SCAN")
	forceSkills := flag.Bool("force-skills", false, "Com -init: reinstala/atualiza todas as skills configuradas, mesmo as já presentes")
	force := flag.Bool("force", false, "Com -init: sobrescreve .makercycle/agents/*.md com os templates embutidos")
	saveGlobal := flag.Bool("save-global", false, "Copia .makercycle/config/models.env para ~/.makercycle/config/models.env (herança global)")
	saveGlobalKeys := flag.Bool("save-global-keys", false, "Mescla as chaves de API de .makercycle/config/secrets.env em ~/.makercycle/config/secrets.env (-force sobrescreve conflitos)")
	var yesFlag bool
	flag.BoolVar(&yesFlag, "yes", false, "Com -setup/-init: aceita as propostas sem perguntar (nunca exporta chaves)")
	flag.BoolVar(&yesFlag, "y", false, "Atalho de -yes")
	stackNameFlag := flag.String("stack", "", "Com -setup/-init: preset da stack (go, node-api, node-front, python, rust)")
	dbFlag := flag.String("db", "", "Com -setup/-init: banco de dados (postgres, sqlite, mysql, mongodb, none)")
	versionFlag := flag.Bool("version", false, "Imprime a versão do makercycle e sai")
	selectStackFlag := flag.Bool("select-stack", false, "Abre o menu de seleção de stack mesmo com .makercycle/config/project.env válido e salva a escolha")
	stageFlag := flag.Int("stage", 1, "Etapa inicial do MakerCycle: 1 a 5 (1: Plan, 2: Challenge, 3: Make, 4: Verify, 5: Gate)")
	maxAttempts := flag.Int("max-attempts", core.GetEnvInt("MC_MAX_ATTEMPTS", 3), "Limite máximo de tentativas no loop (Circuit Breaker)")
	docsDirFlag := flag.String("docs-dir", core.GetEnv("MC_DOCS_DIR", core.GetEnv("MC_DEFAULT_DOCS_DIR", "docs")), "Diretório de documentação")
	var refFlags core.StringList
	flag.Var(&refFlags, "ref", "Arquivo de referência para enriquecer a demanda (repetível; caminho direto ou nome dentro de <DOCS_DIR>/references/)")
	manualFlag := flag.Bool("manual", false, "Pausa ao fim de cada etapa para revisão humana: [Enter]/c continua, r refaz com feedback, s salva checkpoint, q aborta")
	watchFlag := flag.Bool("watch", false, "Acompanha .makercycle/state/PROGRESS.json em tempo real (Go puro, sem LLM) até o fim da execução")
	refineFlag := flag.Bool("refine", false, "Antes da Etapa 1: entrevista curta (até 3 perguntas) e gera <docs>/references/<slug>.md; combine com -task")
	initSkillsFlag := flag.Bool("init-skills", false, "Com -init: provisiona a skill do makercycle em .claude/, .gemini/ e .agents/ mesmo sem as pastas existirem")
	jsonMetrics := flag.Bool("json-metrics", true, "Extrai contagem exata de tokens via --output-format json quando suportado")

	// Bindings desacoplados: troque via .makercycle/config/models.env ou flags CLI
	onbBin := flag.String("scout-bin", core.GetEnv("MC_SCOUT_BIN", "claude"), "Binário da Etapa 0 (SCOUT)")
	onbModel := flag.String("scout-model", core.GetEnv("MC_SCOUT_MODEL", "opus"), "Modelo da Etapa 0 (SCOUT)")
	onbArgs := flag.String("scout-args", core.GetEnv("MC_SCOUT_ARGS", ""), "Argumentos extras do CLI da Etapa 0 (SCOUT)")

	archBin := flag.String("planner-bin", core.GetEnv("MC_PLANNER_BIN", "claude"), "Binário da Etapa 1 (PLANNER)")
	archModel := flag.String("planner-model", core.GetEnv("MC_PLANNER_MODEL", "opus"), "Modelo da Etapa 1 (PLANNER)")
	archSkill := flag.String("planner-skill", core.GetEnv("MC_PLANNER_SKILL", "obra/superpowers"), "Skill da Etapa 1 (PLANNER)")
	archArgs := flag.String("planner-args", core.GetEnv("MC_PLANNER_ARGS", ""), "Argumentos extras do CLI da Etapa 1 (PLANNER)")

	skepBin := flag.String("critic-bin", core.GetEnv("MC_CRITIC_BIN", "agy"), "Binário da Etapa 2 (CRITIC)")
	skepModel := flag.String("critic-model", core.GetEnv("MC_CRITIC_MODEL", "GPT-OSS 120B (Medium)"), "Modelo da Etapa 2 (CRITIC)")
	skepSkill := flag.String("critic-skill", core.GetEnv("MC_CRITIC_SKILL", "google/elephant-goldfish-model"), "Skill da Etapa 2 (CRITIC)")
	skepArgs := flag.String("critic-args", core.GetEnv("MC_CRITIC_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 2 (CRITIC)")

	buildBin := flag.String("maker-bin", core.GetEnv("MC_MAKER_BIN", "agy"), "Binário da Etapa 3 (MAKER)")
	buildModel := flag.String("maker-model", core.GetEnv("MC_MAKER_MODEL", "Gemini 3.8 Flash (High)"), "Modelo da Etapa 3 (MAKER)")
	buildArgs := flag.String("maker-args", core.GetEnv("MC_MAKER_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 3 (MAKER)")
	buildSkill := flag.String("maker-skill", core.GetEnv("MC_MAKER_SKILL", ""), "Skill(s) da Etapa 3 (MAKER), separadas por vírgula")

	sentBin := flag.String("auditor-bin", core.GetEnv("MC_AUDITOR_BIN", "agy"), "Binário da Etapa 4B (AUDITOR)")
	sentModel := flag.String("auditor-model", core.GetEnv("MC_AUDITOR_MODEL", "Claude Sonnet 4.6 (Thinking)"), "Modelo da Etapa 4B (AUDITOR)")
	sentSkill := flag.String("auditor-skill", core.GetEnv("MC_AUDITOR_SKILL", "cloudflare/security-audit-skill"), "Skill da Etapa 4B (AUDITOR)")
	sentArgs := flag.String("auditor-args", core.GetEnv("MC_AUDITOR_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 4B (AUDITOR)")

	arbBin := flag.String("gatekeeper-bin", core.GetEnv("MC_GATEKEEPER_BIN", "agy"), "Binário da Etapa 5 (GATEKEEPER)")
	arbModel := flag.String("gatekeeper-model", core.GetEnv("MC_GATEKEEPER_MODEL", "Claude Sonnet 4.6 (Thinking)"), "Modelo da Etapa 5 (GATEKEEPER)")
	arbArgs := flag.String("gatekeeper-args", core.GetEnv("MC_GATEKEEPER_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 5 (GATEKEEPER)")
	arbSkill := flag.String("gatekeeper-skill", core.GetEnv("MC_GATEKEEPER_SKILL", ""), "Skill(s) da Etapa 5 (GATEKEEPER), separadas por vírgula")

	uiSkill := flag.String("ui-skill", agentskills.UISkillFromEnv(os.Getenv), "Skill de UI anexada ao MAKER/GATEKEEPER quando o PLAN.md marca UI_SKILL: REQUIRED (MC_UI_SKILL)")
	noUI := flag.Bool("no-ui", false, "Desliga a injeção da skill de UI nesta execução, ignorando o UI_SKILL do PLAN.md")

	graphFlag := flag.Bool("graph", false, "Gera .makercycle/state/IMPACT.md via MC_GRAPH_BIN antes do PLANNER (opt-in; também MC_GRAPH_ENABLED=true)")
	knowledgeGraphFlag := flag.Bool("knowledge-graph", false, "Gera .makercycle/state/KNOWLEDGE_IMPACT.md via MC_KNOWLEDGE_GRAPH_BIN (Graphify) antes do PLANNER (opt-in; também MC_KNOWLEDGE_GRAPH_ENABLED=true)")
	graphifyAdapterFlag := flag.String("graphify-adapter", "", "Modo adaptador: executa graphify query <alvo> e imprime JSON para MC_KNOWLEDGE_GRAPH_BIN")
	abDirFlag := flag.String("ab-dir", "", "Experimento A/B: pasta FORA do repositório para os registros (padrão com -ab-arm: ~/.makercycle/experiments/<repo>/<AAAA-MM-DD>/)")
	abArmFlag := flag.String("ab-arm", "", "Experimento A/B: nome do braço (ex.: A-high-sem-grafo, B-high-codegraph); ativa o registro")
	abExpectedFlag := flag.String("ab-expected", "", "Experimento A/B: arquivos gabarito separados por vírgula (recall/precisão do IMPACT.md)")

	worktreeFlag := flag.Bool("worktree", false, "Executa o ciclo num git worktree isolado, criado do HEAD (também MC_ISOLATE_WORKTREE=true)")
	worktreeDirFlag := flag.String("worktree-dir", "", "Pasta-mãe dos worktrees, fora do repositório (padrão: ~/.makercycle/worktrees)")

	os.Args = manualreview.NormalizeArgs(os.Args)
	flag.Parse()

	if *versionFlag {
		fmt.Println(GetVersion())
		return
	}

	// Modo adaptador do Graphify (PRD 3, G2): roda antes de logs, RESUME, .makercycle/ e autenticação.
	if *graphifyAdapterFlag != "" {
		if err := knowledge.RunGraphifyAdapter(context.Background(), *graphifyAdapterFlag, os.Getenv, knowledge.ExecGraphRunner, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	// Monitor local (PRD 4, A3): Go puro, sem LLM e sem chave de API; roda antes de validar flags e de criar .makercycle/.
	if *watchFlag {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		st, werr := cycle.RunWatch(ctx, cycle.WatchConfig{Path: cycle.ProgressPath, Out: os.Stdout, TTY: core.IsTerminal(os.Stdout), Interval: time.Second, Now: time.Now})
		stop()
		if werr != nil && !errors.Is(werr, context.Canceled) {
			fmt.Fprintln(os.Stderr, werr)
			os.Exit(1)
		}
		os.Exit(cycle.WatchExitCode(st))
	}

	setFlags := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })

	if *initSkillsFlag && !*initMode {
		runlog.Fatal("a flag -init-skills só pode ser usada junto com -init")
	}

	if err := (setupflow.SetupFlags{Setup: *setupMode, Init: *initMode, Task: *taskFlag != "", SaveGlobal: *saveGlobal, SaveGlobalKeys: *saveGlobalKeys, Yes: yesFlag,
		Stack: *stackNameFlag, StackSet: setFlags["stack"], Database: *dbFlag, DatabaseSet: setFlags["db"]}).Validate(); err != nil {
		runlog.Fatal("%v", err)
	}

	if *saveGlobal || *saveGlobalKeys {
		home, _ := os.UserHomeDir()
		if err := setupflow.RunSaveGlobal(os.Stdout, home, setupflow.SaveGlobalOptions{Models: *saveGlobal, Keys: *saveGlobalKeys, Force: *force}); err != nil {
			runlog.Fatal("%v", err)
		}
		if !*initMode {
			runlog.Finish(0)
			return
		}
	}

	if err := cycle.ValidateRunFlags(*taskFlag, *demandFlag, *resumeFlag, setFlags["stage"]); err != nil {
		runlog.Fatal("%v", err)
	}
	if err := cycle.ValidateRefineFlags(*refineFlag, *demandFlag, *resumeFlag, *stageFlag, setFlags["stage"]); err != nil {
		runlog.Fatal("%v", err)
	}

	if err := core.EnsureMakerCycleDirs(); err != nil {
		runlog.Fatal("Erro ao criar estrutura .makercycle/: %v", err)
	}

	scout := core.AgentBinding{Label: "ETAPA 0", Stage: "SCAN", Alias: "SCOUT", Bin: *onbBin, Model: *onbModel, Args: *onbArgs}
	planner := core.AgentBinding{Label: "ETAPA 1", Stage: "PLAN", Alias: "PLANNER", Bin: *archBin, Model: *archModel, Skill: *archSkill, Args: *archArgs}
	critic := core.AgentBinding{Label: "ETAPA 2", Stage: "CHALLENGE", Alias: "CRITIC", Bin: *skepBin, Model: *skepModel, Skill: *skepSkill, Args: *skepArgs}
	maker := core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Bin: *buildBin, Model: *buildModel, Skill: *buildSkill, Args: *buildArgs}
	auditor := core.AgentBinding{Label: "ETAPA 4B", Stage: "VERIFY: HARDEN", Alias: "AUDITOR", Bin: *sentBin, Model: *sentModel, Skill: *sentSkill, Args: *sentArgs}
	gatekeeper := core.AgentBinding{Label: "ETAPA 5", Stage: "GATE", Alias: "GATEKEEPER", Bin: *arbBin, Model: *arbModel, Skill: *arbSkill, Args: *arbArgs}

	reader := bufio.NewReader(os.Stdin)

	// =========================================================================
	// -init: verificação de binários, instalação de skills e estrutura de pastas
	// =========================================================================
	home, _ := os.UserHomeDir()
	docsDir := setupflow.NormalizeDocsDir(*docsDirFlag)
	steps := setupflow.StepOptions{AssumeYes: yesFlag, Stack: *stackNameFlag, Database: *dbFlag, Home: home, SelectStack: *selectStackFlag,
		Exec: setupflow.ExecFlags(setFlags, *worktreeFlag, *graphFlag, *knowledgeGraphFlag)}
	if *initMode {
		setupflow.RunInit(setupflow.InitOptions{
			DocsDir:     docsDir,
			Steps:       steps,
			Agents:      []core.AgentBinding{scout, planner, critic, maker, auditor, gatekeeper},
			Force:       *force,
			ForceSkills: *forceSkills,
			InitSkills:  *initSkillsFlag,
			JSONMetrics: *jsonMetrics,
			SetFlags:    setFlags,
			Reader:      reader,

			AgentsFS:       assets.AgentsFS,
			ModelsEnv:      assets.ModelsEnv,
			AssistantSkill: makercycle.AssistantSkill,
		})
		return
	}

	authMode, err := projectsetup.ResolveAuthMode(os.Getenv("MC_AUTH_MODE"))
	if err != nil {
		runlog.Fatal("%v", err)
	}
	projectKeys, keysErr := projectsetup.ReadProjectAPIKeys(projectsetup.ProjectEnvPath)
	if keysErr != nil {
		fmt.Printf("[AVISO] %v\n", keysErr)
	}
	needsAuth := !(*setupMode && projectsetup.IsGreenfieldProject(".")) // projeto novo não chama o SCOUT
	if err := projectsetup.ValidateAuthConfig(authMode, projectsetup.ProjectAwareGetenv(projectKeys, os.Getenv)); err != nil && needsAuth {
		runlog.Fatal("%v", err)
	}
	omni := projectsetup.LoadOmniRouteConfig(os.Getenv)

	// =========================================================================
	// ETAPA 0 — SCAN (-setup): ANÁLISE DE PROJETO EXISTENTE
	// =========================================================================
	manual := *manualFlag
	if *setupMode {
		if manual {
			projectsetup.DefaultPromptTimeout = manualreview.DatabasePromptTimeout
		}
		setupflow.RunProjectSetup(reader, scout, docsDir, *jsonMetrics, manual, steps)
		runlog.Finish(0)
		return
	}

	if hint := setupflow.TaskHint(*taskFlag != "" && core.IsTerminal(os.Stdout), docsDir); hint != "" {
		fmt.Println(hint)
	}

	wtCfg, err := cycle.ResolveWorktreeConfig(setFlags["worktree"], *worktreeFlag, *worktreeDirFlag, *resumeFlag, os.Getenv)
	if err != nil {
		runlog.Fatal("%v", err)
	}
	var wt *cycle.WorktreeSession // nil = sem isolamento
	mainDir, err := os.Getwd()
	if err != nil {
		runlog.Fatal("%v", err)
	}

	var (
		startStage   int
		firstAttempt = 1
		stack        core.StackConfig
		demandFile   string
		task         = strings.TrimSpace(*taskFlag)
	)

	if *resumeFlag {
		st, err := cycle.LoadResumeState(cycle.ResumeEnvPath)
		if err != nil {
			runlog.Fatal("%v", err)
		}
		startStage = st.Stage
		firstAttempt = st.Attempt
		if strings.TrimSpace(st.Demand) != "" {
			df, err := cycle.ResolveDemandFlag(st.Demand, docsDir)
			if err != nil {
				runlog.Fatal("%v", err)
			}
			demandFile = df
		}
		resStack, err := cycle.ResumeStack(st.Stack, projectsetup.ProjectEnvPath, ".")
		if err != nil {
			runlog.Fatal("%v", err)
		}
		stack = resStack
		manual = manualreview.ResolveMode(st.Manual, *manualFlag, setFlags["manual"])
		setFlags["graph"], *graphFlag = cycle.ResumeFlag(st.Graph, setFlags["graph"], *graphFlag)
		setFlags["knowledge-graph"], *knowledgeGraphFlag = cycle.ResumeFlag(st.KnowledgeGraph, setFlags["knowledge-graph"], *knowledgeGraphFlag)
		if st.Worktree != "" {
			if wt, err = cycle.AttachWorktree(wtCfg, mainDir, docsDir, st); err != nil {
				runlog.Fatal("%v", err)
			}
		} else if wtCfg.Enabled {
			fmt.Println("[AVISO] A execução pausada não usava worktree; a retomada segue sem isolamento.")
		}
	} else {
		var stageErr error
		startStage, stageErr = core.ResolveStage(*stageFlag)
		if stageErr != nil {
			runlog.Fatal("%v", stageErr)
		}

		if *demandFlag != "" {
			df, err := cycle.ResolveDemandFlag(*demandFlag, docsDir)
			if err != nil {
				runlog.Fatal("%v", err)
			}
			demandFile = df
		}

		s, err := projectsetup.ResolveRunStack(reader, os.Stdout, projectsetup.ProjectEnvPath, *selectStackFlag)
		if err != nil {
			runlog.Fatal("%v", err)
		}
		stack = s

		if wtCfg.Enabled {
			// Valida antes de registrar a demanda; o worktree só é criado antes da Etapa 1.
			if wt, err = cycle.PlanWorktree(wtCfg, mainDir, home, docsDir, runID); err != nil {
				runlog.Fatal("%v", err)
			}
			if dirty, dirtyErr := knowledge.GitWorkspaceDirty(docsDir); dirtyErr == nil && dirty {
				fmt.Println("[AVISO] Há alterações não commitadas: elas ficam fora do worktree, que é criado a partir do HEAD.")
			}
		}
	}

	if manual {
		projectsetup.DefaultPromptTimeout = manualreview.DatabasePromptTimeout
	}
	reviewer := manualreview.Reviewer{Enabled: manual, In: reader, Out: os.Stdout, DocsDir: docsDir}

	if demandFile != "" {
		t, err := cycle.DemandTitle(demandFile)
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
		refiner := cycle.ResolveRefineBinding(planner, os.Getenv)
		runlog.PrintBanner("REFINAMENTO — -refine", fmt.Sprintf("Modelo: %s (%s) | até %d perguntas", refiner.Model, refiner.Bin, cycle.RefineMaxQuestions))
		res, rerr := cycle.RunRefine(task, docsDir, cycle.RefineDeps{
			Run: func(p string) (string, core.TokenStats, error) {
				start := time.Now()
				r := projectsetup.RunAgentStep(refiner, p, *jsonMetrics, authMode, omni)
				telemetry.RecordEvent(runID, "S1R", refiner.Alias, r.Model, 1, r.Stats, time.Since(start).Seconds())
				if r.Quota {
					return r.Output, r.Stats, errors.New("limite de cota/tokens atingido")
				}
				return r.Output, r.Stats, r.Err
			},
			In: reader, Out: os.Stdout, Timeout: projectsetup.DefaultPromptTimeout,
			ContextPath: filepath.Join(docsDir, "PROJECT_CONTEXT.md"),
		})
		if rerr != nil {
			runlog.Fatal("%v", rerr)
		}
		if !res.Start {
			runlog.Finish(0)
		}
		refFlags = append(refFlags, res.RefName)
	}

	refs, refErr := cycle.ResolveReferences(refFlags, docsDir)
	if refErr != nil {
		runlog.Fatal("%v", refErr)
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
			runlog.Fatal("A descrição da demanda não pode estar vazia na Etapa 1.")
		}
	}

	modelsSummary := fmt.Sprintf("F1:%s | F2:%s | F3:%s | F4B:%s | F5:%s",
		planner.Model, critic.Model, maker.Model, auditor.Model, gatekeeper.Model)

	// Log completo da execução em <DOCS_DIR>/logs/ (um arquivo por execução).
	logSuffix := fmt.Sprintf("stage%d", startStage)
	if task != "" {
		logSuffix = core.Slugify(task)
	}
	runlog.StartRunLog(docsDir, logSuffix)
	logName := ""
	if runlog.Current != nil {
		logName = runlog.Current.Name
	}

	if demandFile == "" && task != "" {
		demandFile = cycle.RegisterDemandInDocs(docsDir, stack.Name, task, modelsSummary, logName, refs)
		fmt.Printf("\n[DOCS] Demanda registrada em: %s\n", demandFile)
	}

	runlog.LogBlock("CABEÇALHO DA EXECUÇÃO", runlog.BuildRunHeader(stack, []core.AgentBinding{planner, critic, maker, auditor, gatekeeper},
		task, demandFile, startStage, *maxAttempts, docsDir))
	if len(refs) > 0 {
		fmt.Printf("[DOCS] Referências anexadas à demanda: %s\n", strings.Join(refs, ", "))
		runlog.LogEvent("Referências anexadas à demanda: %s", strings.Join(refs, ", "))
	}

	var totalTokens core.TokenStats
	notifyEnabled, err := cycle.ResolveNotifyEnabled(os.Getenv)
	if err != nil {
		runlog.Fatal("%v", err)
	}
	progressLog := ""
	if runlog.Current != nil {
		progressLog = runlog.Current.Path
	}
	progress := cycle.NewProgressReporter(cycle.ProgressConfig{Path: wt.MainPath(cycle.ProgressPath), Lines: cycle.ProgressLinesWriter(core.IsTerminal(os.Stdout), os.Stderr),
		Notify: cycle.NewNotifier(notifyEnabled, runtime.GOOS, exec.LookPath, cycle.StartDetached), Now: time.Now,
		RunID: runID, Demand: demandFile, LogFile: progressLog, MaxAttempts: *maxAttempts})
	runlog.OnExit(func(code int) { progress.Finish(cycle.ProgressExitOutcome(code)) })
	tracker := cycle.NewStageTrackerWithProgress(os.Stdout, progress)

	if startStage <= 1 && projectsetup.ShouldPromptDatabaseOnTask(projectsetup.CurrentDatabase(projectsetup.ProjectEnvPath, os.Getenv), task) {
		if _, dbErr := projectsetup.ChooseDatabase(reader, os.Stdout, projectsetup.ProjectEnvPath, stack.Name, task, projectsetup.DefaultPromptTimeout); dbErr != nil {
			fmt.Printf("[AVISO] Não foi possível salvar MC_DATABASE: %v\n", dbErr)
			runlog.LogEvent("AVISO: falha ao salvar MC_DATABASE: %v", dbErr)
		}
	}
	database := projectsetup.CurrentDatabase(projectsetup.ProjectEnvPath, os.Getenv)

	// Perfil de esforço do planejamento (PRD 1 v2.2): valida na fronteira, antes da Etapa 1.
	planEffortLevel, err := planning.ResolveEffort(os.Getenv)
	if err != nil {
		runlog.Fatal("%v", err)
	}
	planMaxFiles, err := planning.ResolveMaxFiles(os.Getenv, planEffortLevel)
	if err != nil {
		runlog.Fatal("%v", err)
	}
	effortPrompt, err := planning.PlannerEffortInstruction(assets.ProfilesFS, planEffortLevel, planMaxFiles)
	if err != nil {
		runlog.Fatal("Perfil de esforço %q: %v", planEffortLevel, err)
	}
	planStats := planning.Telemetry{Effort: planEffortLevel}
	if planEffortLevel != planning.EffortLow {
		runlog.LogEvent("Perfil de esforço do PLANNER: %s", planEffortLevel)
	}

	// Grafo de impacto, zonas proibidas e experimento A/B (PRD 2 v2.1): valida na fronteira.
	graphEnabled, err := knowledge.ResolveGraphEnabled(setFlags["graph"], *graphFlag, os.Getenv)
	if err != nil {
		runlog.Fatal("%v", err)
	}
	graphCfg := knowledge.ResolveGraphConfig(os.Getenv, graphEnabled)
	knowledgeEnabled, err := knowledge.ResolveKnowledgeEnabled(setFlags["knowledge-graph"], *knowledgeGraphFlag, os.Getenv)
	if err != nil {
		runlog.Fatal("%v", err)
	}
	knowledgeCfg := knowledge.ResolveKnowledgeConfig(os.Getenv, knowledgeEnabled)
	forbiddenPaths, err := knowledge.ResolveForbiddenPaths(os.Getenv)
	if err != nil {
		runlog.Fatal("%v", err)
	}
	if len(forbiddenPaths) > 0 {
		runlog.LogEvent("Caminhos proibidos (MC_FORBIDDEN_PATHS): %s", strings.Join(forbiddenPaths, ", "))
	}
	cwd, _ := os.Getwd()
	runStart := time.Now()
	expCfg, err := knowledge.ResolveExperimentConfig(*abDirFlag, *abArmFlag, *abExpectedFlag, home, cwd, time.Now())
	if err != nil {
		runlog.Fatal("%v", err)
	}

	agentskills.PreflightSkills(agentskills.StageSkills(startStage, planner, critic, auditor))

	modeNote := ""
	if manual {
		modeNote = " | Modo: manual"
		runlog.LogEvent("Modo -manual ativo: pausa ao fim de cada etapa")
	}
	runlog.PrintBanner("MAKERCYCLE INICIADO",
		fmt.Sprintf("Stack: %s | Docs: /%s | Max Tentativas: %d%s\nBindings: %s", stack.Name, docsDir, *maxAttempts, modeNote, modelsSummary))

	graphState, knowledgeState := strconv.FormatBool(graphCfg.Enabled), strconv.FormatBool(knowledgeCfg.Enabled)

	handleQuotaPause := func(stage int, stageLabel string, res projectsetup.AgentResult, attempt int) {
		st := cycle.ResumeState{Stage: stage, Demand: demandFile, Stack: stack.Name, Attempt: attempt, Manual: manual, Graph: graphState, KnowledgeGraph: knowledgeState}
		st = activeWorktree.WithResume(st)
		activeWorktree.SetOutcome(cycle.WorktreePaused)
		if err := cycle.WriteResumeState(activeWorktree.MainPath(cycle.ResumeEnvPath), st); err != nil {
			runlog.Fatal("Erro ao salvar estado de retomada: %v", err)
		}
		report := cycle.QuotaInterruptionReport(st, stageLabel, projectsetup.FormatResetETA(time.Now(), res.ResetIn, res.HasReset))
		fmt.Print(report)
		runlog.LogBlock("INTERRUPÇÃO POR COTA/TOKENS", report)
		if demandFile != "" {
			cycle.UpdateDemandStatus(demandFile, "QUOTA_PAUSED", attempt, totalTokens)
		}
		telemetry.RecordRunPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, "QUOTA_PAUSED", "Limite de cota/tokens atingido", planStats)
		runlog.Finish(cycle.ExitQuota)
	}

	// Encerramentos do modo -manual: [s] salva checkpoint (sai com 0) e [q] aborta (sai com 6).
	handleManualSave := func(stageCode string, attempt int, specApproved bool) {
		next, err := manualreview.ResumeStage(stageCode, specApproved)
		if err != nil {
			runlog.Fatal("%v", err)
		}
		st := cycle.ResumeState{Stage: next, Demand: demandFile, Stack: stack.Name, Attempt: attempt, Manual: true, Graph: graphState, KnowledgeGraph: knowledgeState}
		st = activeWorktree.WithResume(st)
		activeWorktree.SetOutcome(cycle.WorktreePaused)
		resumePath := activeWorktree.MainPath(cycle.ResumeEnvPath)
		if err := cycle.WriteResumeState(resumePath, st); err != nil {
			runlog.Fatal("Erro ao salvar estado de retomada: %v", err)
		}
		msg := fmt.Sprintf("[MANUAL] Checkpoint salvo em %s (retomada na Etapa %d). Continue com: makercycle -resume", resumePath, next)
		fmt.Println(msg)
		runlog.LogEvent("%s", msg)
		telemetry.RecordRunPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, manualreview.SaveStatus, "Checkpoint salvo no modo -manual após "+stageCode, planStats)
		progress.Finish(cycle.ProgressPaused, "CHECKPOINT")
		runlog.Finish(0)
	}
	handleManualAbort := func(stageCode string, attempt int) {
		cycle.UpdateDemandStatus(demandFile, manualreview.AbortStatus, attempt, totalTokens)
		telemetry.RecordRunPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, manualreview.AbortStatus, "Execução abortada pelo usuário no modo -manual após "+stageCode, planStats)
		runlog.PrintBanner("MAKERCYCLE ABORTADO — MODO MANUAL",
			fmt.Sprintf("Execução abortada pelo usuário após a etapa %s | Gasto Total: %s", stageCode, totalTokens.Format()))
		runlog.Finish(manualreview.ExitAbort)
	}
	// pending = tokens ainda não somados a totalTokens (só não-zero nas E1/E2, cujo total é somado pelo runSpecLoop).
	handleManualAction := func(stageCode, action string, err error, attempt int, specApproved bool, pending core.TokenStats) {
		if err != nil {
			runlog.Fatal("%v", err)
		}
		switch action {
		case manualreview.ActionSave:
			totalTokens.Add(pending)
			handleManualSave(stageCode, attempt, specApproved)
		case manualreview.ActionAbort:
			totalTokens.Add(pending)
			handleManualAbort(stageCode, attempt)
		}
	}

	// =========================================================================
	// ETAPA 1 (PRÉ) — MAPA DE IMPACTO: IMPACT.md via CLI de grafo externa (opt-in, PRD 2 v2.1)
	// =========================================================================
	var impactOut knowledge.ImpactOutcome
	var knowledgeOut knowledge.KnowledgeOutcome
	if startStage <= 1 {
		knowledge.ClearImpactState(knowledge.ImpactReportPath, knowledge.ImpactTargetsPath)
		if graphCfg.Enabled {
			runlog.PrintBanner("ETAPA 1 (PRÉ): MAPA DE IMPACTO — GRAFO",
				fmt.Sprintf("Binário: %s | Consulta: %s", graphCfg.Bin, graphCfg.Args))
			impactDeps := knowledge.NewImpactDeps(docsDir)
			impactDeps.ExtractTargets = func(t string) ([]string, error) {
				start := time.Now()
				res := projectsetup.RunAgentStep(planner, knowledge.BuildImpactTargetsPrompt(t, docsDir), *jsonMetrics, authMode, omni)
				telemetry.RecordEvent(runID, "S1T", planner.Alias, res.Model, 1, res.Stats, time.Since(start).Seconds())
				totalTokens.Add(res.Stats)
				if res.Quota {
					return nil, errors.New("limite de cota/tokens atingido")
				}
				if res.Err != nil {
					return nil, res.Err
				}
				content, readErr := core.ReadFile(knowledge.ImpactTargetsPath)
				if readErr != nil {
					return nil, readErr
				}
				return knowledge.ParseImpactTargets(content), nil
			}
			var impactErr error
			impactOut, impactErr = knowledge.GenerateImpact(context.Background(), graphCfg, task, impactDeps)
			if impactErr != nil {
				runlog.Fatal("%v", impactErr)
			}
			for _, w := range impactOut.Warnings {
				fmt.Printf("[AVISO] %s\n", w)
				runlog.LogEvent("AVISO: %s", w)
			}
			if impactOut.Status == knowledge.ImpactGenerated {
				if wErr := knowledge.WriteImpactReport(knowledge.ImpactReportPath, impactOut.Report); wErr != nil {
					fmt.Printf("[AVISO] Não foi possível gravar %s: %v\n", knowledge.ImpactReportPath, wErr)
					runlog.LogEvent("AVISO: falha ao gravar %s: %v", knowledge.ImpactReportPath, wErr)
				} else if content, rErr := core.ReadFile(knowledge.ImpactReportPath); rErr == nil {
					runlog.LogBlock(knowledge.ImpactReportPath, content)
				}
			}
			telemetry.RecordEvent(runID, "S1G", "GRAPH", graphCfg.Bin, 1, core.TokenStats{}, impactOut.Duration.Seconds())
		}

		// Grafo de conhecimento (PRD 3): independente do CodeGraph; qualquer falha vira [AVISO] e o ciclo segue.
		knowledge.ClearKnowledgeState()
		if knowledgeCfg.Enabled {
			runlog.PrintBanner("ETAPA 1 (PRÉ): MAPA DE CONHECIMENTO — GRAFO DOCUMENTAL",
				fmt.Sprintf("Binário: %s | Consulta: %s", knowledgeCfg.Bin, knowledgeCfg.Args))
			logBase := ""
			if runlog.Current != nil {
				logBase = filepath.Base(runlog.Current.Path)
			}
			knowledgeOut = knowledge.GenerateKnowledgeImpact(context.Background(), knowledgeCfg, task, impactOut.Report.Targets, docsDir, knowledge.NewKnowledgeDeps(docsDir, logBase))
			for _, w := range knowledgeOut.Warnings {
				fmt.Printf("[AVISO] %s\n", w)
				runlog.LogEvent("AVISO: %s", w)
			}
			if knowledgeOut.Status == knowledge.ImpactGenerated {
				if wErr := knowledge.WriteKnowledgeReport(knowledge.KnowledgeImpactPath, knowledgeOut.Report, docsDir); wErr != nil {
					fmt.Printf("[AVISO] Não foi possível gravar %s: %v\n", knowledge.KnowledgeImpactPath, wErr)
					runlog.LogEvent("AVISO: falha ao gravar %s: %v", knowledge.KnowledgeImpactPath, wErr)
				} else if content, rErr := core.ReadFile(knowledge.KnowledgeImpactPath); rErr == nil {
					runlog.LogBlock(knowledge.KnowledgeImpactPath, content)
				}
			}
			telemetry.RecordEvent(runID, "S1K", "KNOWLEDGE_GRAPH", knowledgeCfg.Bin, 1, core.TokenStats{}, knowledgeOut.Duration.Seconds())
		}
	} else {
		if graphCfg.Enabled {
			fmt.Println("[AVISO] -graph só gera o IMPACT.md ao iniciar na Etapa 1; reaproveitando o existente, se houver")
		}
		if knowledgeCfg.Enabled {
			fmt.Println("[AVISO] -knowledge-graph só gera o KNOWLEDGE_IMPACT.md ao iniciar na Etapa 1; reaproveitando o existente, se houver")
		}
	}
	impactReady := knowledge.ImpactAvailable(knowledge.ImpactReportPath)
	knowledgeReady := knowledge.KnowledgeAvailable(knowledge.KnowledgeImpactPath)

	// Experimento A/B (PRD 2 v2.1, L8): os registros são gravados fora do repositório ao fim da execução.
	if expCfg.Enabled {
		head, _ := knowledge.GitHeadCommit()
		dirty, dirtyErr := knowledge.GitWorkspaceDirty(docsDir)
		expRun := knowledge.ExperimentRun{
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
		telemetry.ExperimentHook = func(status string, tokens core.TokenStats, plan planning.Telemetry) {
			telemetry.ExperimentHook = nil // finaliza uma vez só
			res := knowledge.ExperimentResult{
				Status: status, Tokens: tokens, Plan: plan, Duration: time.Since(runStart),
				GraphDuration: impactOut.Duration, KnowledgeDuration: knowledgeOut.Duration, Forbidden: forbiddenPaths, FinishedAt: time.Now(),
			}
			res.Changed, _ = knowledge.GitChangedFiles()
			res.Diff, _ = projectsetup.ExecCapture("git", []string{"diff", "HEAD"})
			if planContent, rErr := core.ReadFile(agentskills.PlanFilePath); rErr == nil {
				res.Tasks = planning.ParseTasks(planContent)
			}
			if knowledge.ImpactAvailable(knowledge.ImpactReportPath) {
				if impactContent, rErr := core.ReadFile(knowledge.ImpactReportPath); rErr == nil {
					res.ImpactAvailable = true
					res.ImpactFiles = knowledge.ParseImpactFiles(impactContent)
				}
			}
			if knowledge.KnowledgeAvailable(knowledge.KnowledgeImpactPath) {
				if knowledgeContent, rErr := core.ReadFile(knowledge.KnowledgeImpactPath); rErr == nil {
					res.KnowledgeAvailable = true
					res.KnowledgeFiles = knowledge.ParseKnowledgeFiles(knowledgeContent)
				}
			}
			logPath := ""
			if runlog.Current != nil {
				logPath = runlog.Current.Path
			}
			if fErr := knowledge.FinalizeExperiment(expCfg, expRun, res, knowledge.ExperimentArtifacts(logPath)); fErr != nil {
				fmt.Printf("[AVISO] Falha ao gravar o registro do experimento A/B: %v\n", fErr)
				runlog.LogEvent("AVISO: falha ao gravar o registro do experimento A/B: %v", fErr)
				return
			}
			msg := fmt.Sprintf("[A/B] Registro salvo em %s", knowledge.ExperimentRunDir(expCfg, runID))
			fmt.Println(msg)
			runlog.LogEvent("%s", msg)
		}
	}

	// Os mapas e o experimento A/B já foram preparados na main: daqui em diante os agentes rodam no worktree.
	refs, err = wt.Enter(demandFile, refs)
	if err != nil {
		runlog.Fatal("Falha ao preparar o worktree: %v", err)
	}
	if wt != nil {
		activeWorktree = wt
		telemetry.ResolvePath = wt.MainPath
		runlog.OnExit(func(int) { wt.Close(os.Stdout) })
		msg := fmt.Sprintf("[WORKTREE] Execução isolada em %s", wt.WorkDir)
		fmt.Println(msg)
		runlog.LogEvent("%s", msg)
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		go func() {
			<-signals
			runlog.Interrupted.Store(true)
			runlog.Finish(cycle.ExitInterrupted)
		}()
	}

	// =========================================================================
	// ETAPAS 1 e 2 — PLAN (PLANNER) <-> CHALLENGE (CRITIC): loop autônomo até MC_MAX_ATTEMPTS
	// =========================================================================
	if startStage <= 2 {
		criticAttempt := 1
		var specTokens core.TokenStats // tokens de todas as execuções das E1/E2 (inclui os [r] do modo -manual)
		deps := cycle.SpecLoopDeps{
			RunPlanner: func(a int) projectsetup.AgentResult {
				var res projectsetup.AgentResult
				var acc core.TokenStats
				action, err := reviewer.Review("E1", func(fb string) bool {
					runlog.PrintBanner(fmt.Sprintf("ETAPA 1: PLAN — PLANNER (Tentativa %d/%d)", a, *maxAttempts),
						fmt.Sprintf("Skill: %s | Modelo: %s (%s)%s", planner.Skill, planner.Model, planner.Bin, planning.EffortBannerSuffix(planEffortLevel, planMaxFiles)))
					prompt := manualreview.AppendFeedback(projectsetup.WithDatabaseContext(cycle.BuildPlannerPrompt(planner.Skill, docsDir, stack.Name, task, demandFile, refs, a)+effortPrompt+knowledge.ImpactPlannerInstruction(impactReady)+knowledge.KnowledgePlannerInstruction(knowledgeReady)+knowledge.ForbiddenPathsInstruction("PLANNER", forbiddenPaths), database), fb)
					start := time.Now()
					progress.StageStart("S1", a)
					res = projectsetup.RunAgentStep(planner, prompt, *jsonMetrics, authMode, omni)
					telemetry.RecordEvent(runID, "S1", planner.Alias, res.Model, a, res.Stats, time.Since(start).Seconds())
					acc.Add(res.Stats)
					specTokens.Add(res.Stats)
					ok := !res.Quota && res.Err == nil
					if ok {
						runlog.ReportTokens(planner, res.Stats)
						tracker.Finish("S1", time.Since(start), res.Stats)
					}
					return ok
				})
				res.Stats = acc
				handleManualAction("E1", action, err, 1, false, specTokens)
				return res
			},
			RunCritic: func(a int) projectsetup.AgentResult {
				criticAttempt = a
				var res projectsetup.AgentResult
				var acc core.TokenStats
				action, err := reviewer.Review("E2", func(fb string) bool {
					_ = os.Remove(core.SpecReviewPath) // um [r] não pode ler o parecer da execução anterior
					runlog.PrintBanner(fmt.Sprintf("ETAPA 2: CHALLENGE — CRITIC (Tentativa %d/%d)", a, *maxAttempts),
						fmt.Sprintf("Skill: %s | Modelo: %s (%s)", critic.Skill, critic.Model, critic.Bin))
					prompt := manualreview.AppendFeedback(cycle.BuildCriticPrompt(critic.Skill, docsDir)+planning.CriticEffortInstruction(planEffortLevel, planMaxFiles)+knowledge.CriticImpactInstruction(impactReady)+knowledge.CriticKnowledgeInstruction(knowledgeReady)+knowledge.ForbiddenPathsInstruction("CRITIC", forbiddenPaths), fb)
					start := time.Now()
					progress.StageStart("S2", a)
					res = projectsetup.RunAgentStep(critic, prompt, *jsonMetrics, authMode, omni)
					telemetry.RecordEvent(runID, "S2", critic.Alias, res.Model, a, res.Stats, time.Since(start).Seconds())
					acc.Add(res.Stats)
					specTokens.Add(res.Stats)
					ok := !res.Quota && res.Err == nil
					if ok {
						runlog.ReportTokens(critic, res.Stats)
						tracker.Finish("S2", time.Since(start), res.Stats)
					}
					return ok
				})
				res.Stats = acc
				specApproved := false
				if action == manualreview.ActionSave {
					review, _ := core.ReadFile(core.SpecReviewPath)
					specApproved = strings.Contains(review, core.SpecApprovedMarker)
				}
				handleManualAction("E2", action, err, 1, specApproved, specTokens)
				return res
			},
			ClearReview: func() { _ = os.Remove(core.SpecReviewPath) }, // evita ler um parecer de rodada anterior
			ReadReview: func() (string, error) {
				c, err := core.ReadFile(core.SpecReviewPath)
				if err == nil {
					runlog.LogBlock(core.SpecReviewPath+" (tentativa "+strconv.Itoa(criticAttempt)+")", c)
				}
				return c, err
			},
			Out: os.Stdout,
		}
		outcome := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: startStage, MaxAttempts: *maxAttempts}, deps)
		totalTokens.Add(outcome.Tokens)
		planStats = planning.CollectTelemetryAt(agentskills.PlanFilePath, planEffortLevel, planMaxFiles, outcome.Attempts)

		switch outcome.Status {
		case cycle.SpecLoopQuota:
			agent := planner
			if outcome.Stage == 2 {
				agent = critic
			}
			handleQuotaPause(outcome.Stage, agent.Label+": "+agent.Stage, outcome.Result, 1)
		case cycle.SpecLoopFailed:
			runlog.Fatal("Falha na Etapa %d: %v", outcome.Stage, outcome.Err)
		case cycle.SpecLoopRejected:
			cycle.UpdateDemandStatus(demandFile, "SPEC_REVISION_REQUIRED", 0, totalTokens)
			telemetry.RecordRunPlan(runID, stack.Name, demandFile, *maxAttempts, 0, totalTokens, "SPEC_REVISION_REQUIRED", cycle.SpecAbortNote(outcome.Attempts), planStats)
			runlog.PrintBanner("BLOQUEIO NA ETAPA 2 (CHALLENGE)",
				fmt.Sprintf("O CRITIC reprovou a especificação em %d tentativa(s). Consulte %s.", outcome.Attempts, core.SpecReviewPath))
			runlog.Finish(cycle.ExitSpecRejected)
		case cycle.SpecLoopApproved:
			runlog.LogEvent("Especificação aprovada pelo CRITIC na tentativa %d", outcome.Attempts)
			fmt.Println("\n[OK] Especificação aprovada (SPEC_STATUS: APPROVED). Entrando no ciclo Make -> Verify -> Gate...")
		}
	}

	// =========================================================================
	// LOOP FECHADO: ETAPA 3 (MAKE) -> ETAPA 4 (VERIFY) -> ETAPA 5 (GATE)
	// =========================================================================
	var checksPassed bool
	if startStage > 2 {
		planStats = planning.CollectTelemetryAt(agentskills.PlanFilePath, planEffortLevel, planMaxFiles, 0)
	}
	for attempt := firstAttempt; attempt <= *maxAttempts; attempt++ {
		// ETAPA 3 — MAKE: MAKER (Contexto Limpo)
		if cycle.ShouldRunStage(3, startStage, attempt, firstAttempt) {
			makerSkills := agentskills.StageSkillWithUI(maker.Skill, *uiSkill, agentskills.IsUIRequired(), *noUI)
			makerBanner := fmt.Sprintf("Contexto Higienizado | Modelo: %s (%s)", maker.Model, maker.Bin)
			if makerSkills != "" {
				makerBanner = fmt.Sprintf("Skill: %s | %s", makerSkills, makerBanner)
				runlog.LogEvent("Skills da Etapa 3 (MAKER): %s", makerSkills)
			}

			var res projectsetup.AgentResult
			action, err := reviewer.Review("E3", func(fb string) bool {
				runlog.PrintBanner(fmt.Sprintf("ETAPA 3: MAKE — MAKER (Tentativa %d/%d)", attempt, *maxAttempts), makerBanner)
				execPrompt := manualreview.AppendFeedback(projectsetup.WithDatabaseContext(agentskills.BuildMakerPrompt(makerSkills, docsDir, attempt)+planning.MakerScopeInstruction(planEffortLevel)+knowledge.ForbiddenPathsInstruction("MAKER", forbiddenPaths), database), fb)

				bStart := time.Now()
				progress.StageStart("S3", attempt)
				res = projectsetup.RunAgentStep(maker, execPrompt, *jsonMetrics, authMode, omni)
				telemetry.RecordEvent(runID, "S3", maker.Alias, res.Model, attempt, res.Stats, time.Since(bStart).Seconds())
				totalTokens.Add(res.Stats)
				if res.Quota || res.Err != nil {
					return false
				}
				runlog.ReportTokens(maker, res.Stats)
				tracker.Finish("S3", time.Since(bStart), res.Stats)
				return true
			})
			if res.Quota {
				handleQuotaPause(3, maker.Label+": "+maker.Stage, res, attempt)
			}
			if res.Err != nil {
				runlog.Fatal("Falha na Etapa 3 (MAKER): %v (verifique MC_MAKER_MODEL/MC_MAKER_BIN em .makercycle/config/models.env)", res.Err)
			}
			handleManualAction("E3", action, err, attempt, false, core.TokenStats{})
		}

		// ETAPA 4A & 4B — VERIFY
		if cycle.ShouldRunStage(4, startStage, attempt, firstAttempt) {
			var verifyDur time.Duration // só o tempo de execução (a espera do revisor humano não conta)

			progress.StageStart("S4B", attempt)

			// ETAPA 4A — VERIFY: CHECK: Verificação Determinística
			action, err := reviewer.Review("E4A", func(string) bool {
				vStart := time.Now()
				runlog.PrintBanner(fmt.Sprintf("ETAPA 4A: VERIFY: CHECK (Tentativa %d/%d)", attempt, *maxAttempts),
					fmt.Sprintf("Runner Determinístico (%s)", stack.Name))
				checksPassed = projectsetup.RunDeterministicChecks(stack)
				if len(forbiddenPaths) > 0 {
					changed, gitErr := knowledge.GitChangedFiles()
					if gitErr != nil {
						msg := fmt.Sprintf("[AVISO] Não foi possível listar os arquivos alterados (%v); o AUDITOR e o GATEKEEPER seguem aplicando MC_FORBIDDEN_PATHS pelo contrato", gitErr)
						fmt.Println(msg)
						runlog.LogEvent("%s", msg)
					} else if ok, fpErr := knowledge.ApplyForbiddenPathsCheck(".makercycle/state/VERIFY_REPORT.md", forbiddenPaths, changed); fpErr != nil {
						msg := fmt.Sprintf("[AVISO] Falha na checagem de MC_FORBIDDEN_PATHS: %v", fpErr)
						fmt.Println(msg)
						runlog.LogEvent("%s", msg)
					} else if !ok {
						checksPassed = false
						msg := "[BLOQUEIO] Arquivos em MC_FORBIDDEN_PATHS foram alterados (ver .makercycle/state/VERIFY_REPORT.md)"
						fmt.Println(msg)
						runlog.LogEvent("%s", msg)
					}
				}
				verifyDur += time.Since(vStart)
				return true
			})
			handleManualAction("E4A", action, err, attempt, false, core.TokenStats{})
			if reviewer.Enabled {
				checksPassed = manualreview.VerifyReportPassed(".makercycle/state/VERIFY_REPORT.md", checksPassed) // vale a edição manual
			}

			// ETAPA 4B — VERIFY: HARDEN: AUDITOR
			var res projectsetup.AgentResult
			action, err = reviewer.Review("E4B", func(fb string) bool {
				runlog.PrintBanner(fmt.Sprintf("ETAPA 4B: VERIFY: HARDEN — AUDITOR (Tentativa %d/%d)", attempt, *maxAttempts),
					fmt.Sprintf("Skill: %s | Modelo: %s", auditor.Skill, auditor.Model))

				secPrompt := manualreview.AppendFeedback(agentskills.BuildAuditorPrompt(auditor.Skill)+planning.AuditorScopeInstruction(planEffortLevel)+knowledge.ForbiddenPathsInstruction("AUDITOR", forbiddenPaths), fb)
				secReportPath := ".makercycle/state/SECURITY_REPORT.md"
				var secModBefore time.Time
				if fi, statErr := os.Stat(secReportPath); statErr == nil {
					secModBefore = fi.ModTime()
				}
				sStart := time.Now()
				res = projectsetup.RunAgentStep(auditor, secPrompt, *jsonMetrics, authMode, omni)
				telemetry.RecordEvent(runID, "S4B", auditor.Alias, res.Model, attempt, res.Stats, time.Since(sStart).Seconds())
				totalTokens.Add(res.Stats)
				verifyDur += time.Since(sStart)
				if res.Quota {
					return false
				}
				if res.Err != nil {
					fmt.Printf("[AVISO] AUDITOR (AppSec) retornou erro de processo: %v\n", res.Err)
					runlog.LogEvent("AVISO: AUDITOR retornou erro de processo: %v", res.Err)
				}
				if secContent, readErr := core.ReadFile(secReportPath); readErr == nil {
					runlog.LogBlock(".makercycle/state/SECURITY_REPORT.md (tentativa "+strconv.Itoa(attempt)+")", secContent)
				}
				if fi, statErr := os.Stat(secReportPath); statErr != nil {
					fmt.Printf("[AVISO] AUDITOR não gerou %s. A auditoria de segurança NÃO foi registrada (verifique permissões em MC_AUDITOR_ARGS).\n", secReportPath)
				} else if !secModBefore.IsZero() && !fi.ModTime().After(secModBefore) {
					fmt.Printf("[AVISO] AUDITOR não atualizou %s nesta tentativa; o relatório é de uma execução anterior.\n", secReportPath)
				}
				runlog.ReportTokens(auditor, res.Stats)
				tracker.Finish("S4B", verifyDur, res.Stats)
				return true
			})
			if res.Quota {
				handleQuotaPause(4, auditor.Label+": "+auditor.Stage, res, attempt)
			}
			handleManualAction("E4B", action, err, attempt, false, core.TokenStats{})
		}

		// ETAPA 5 — GATE: GATEKEEPER
		if cycle.ShouldRunStage(5, startStage, attempt, firstAttempt) {
			if startStage == 5 && attempt == firstAttempt {
				if content, err := core.ReadFile(".makercycle/state/VERIFY_REPORT.md"); err == nil {
					checksPassed = strings.Contains(content, "ALL_CHECKS_PASSED")
				}
			}

			gateSkills := agentskills.StageSkillWithUI(gatekeeper.Skill, *uiSkill, agentskills.IsUIRequired(), *noUI)
			gateBanner := fmt.Sprintf("Modelo: %s (%s)", gatekeeper.Model, gatekeeper.Bin)
			if gateSkills != "" {
				gateBanner = fmt.Sprintf("Skill: %s | %s", gateSkills, gateBanner)
				runlog.LogEvent("Skills da Etapa 5 (GATEKEEPER): %s", gateSkills)
			}
			runlog.PrintBanner(fmt.Sprintf("ETAPA 5: GATE — GATEKEEPER (Tentativa %d/%d)", attempt, *maxAttempts), gateBanner)

			if agentskills.IsHumanizerRequired() {
				runlog.LogEvent("Humanizer ativo na Etapa 5 (HUMANIZER: REQUIRED)")
			}
			arbPrompt := projectsetup.WithDatabaseContext(agentskills.BuildGatekeeperPrompt(gateSkills, attempt, *maxAttempts)+planning.GatekeeperScopeInstruction(planEffortLevel)+knowledge.ForbiddenPathsInstruction("GATEKEEPER", forbiddenPaths)+agentskills.HumanizerGateInstruction(agentskills.IsHumanizerRequired(), agentskills.HumanizerSkillAvailable(agentskills.HumanizerSkillPath)), database)

			aStart := time.Now()
			progress.StageStart("S5", attempt)
			res := projectsetup.RunAgentStep(gatekeeper, arbPrompt, *jsonMetrics, authMode, omni)
			telemetry.RecordEvent(runID, "S5", gatekeeper.Alias, res.Model, attempt, res.Stats, time.Since(aStart).Seconds())
			totalTokens.Add(res.Stats)
			if res.Quota {
				handleQuotaPause(5, gatekeeper.Label+": "+gatekeeper.Stage, res, attempt)
			}
			if res.Err != nil {
				runlog.Fatal("Falha na Etapa 5 (GATEKEEPER): %v", res.Err)
			}
			runlog.ReportTokens(gatekeeper, res.Stats)
			tracker.Finish("S5", time.Since(aStart), res.Stats)
			fmt.Printf("[TOKENS ACUMULADOS NO MAKERCYCLE] %s\n", totalTokens.Format())
			runlog.LogEvent("TOKENS ACUMULADOS NO MAKERCYCLE: %s", totalTokens.Format())

			decisionContent, err := core.ReadFile(".makercycle/state/DECISION.md")
			if err != nil {
				runlog.Fatal("Não foi possível ler .makercycle/state/DECISION.md: %v", err)
			}
			runlog.LogBlock(".makercycle/state/DECISION.md (tentativa "+strconv.Itoa(attempt)+")", decisionContent)

			switch {
			case strings.Contains(decisionContent, "DECISION: APPROVE_MERGE"):
				cycle.ClearResumeState(activeWorktree.MainPath(cycle.ResumeEnvPath))
				activeWorktree.SetOutcome(cycle.WorktreeApproved)
				cycle.UpdateDemandStatus(demandFile, "APPROVED", attempt, totalTokens)
				telemetry.RecordRunPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, "APPROVED", "Testes, AppSec e Diff-Judge aprovados", planStats)
				runlog.PrintBanner("MAKERCYCLE CONCLUÍDO — APPROVE_MERGE",
					fmt.Sprintf("Aprovado em %d tentativa(s) | Gasto Total: %s", attempt, totalTokens.Format()))
				runlog.Finish(0)

			case strings.Contains(decisionContent, "DECISION: AMEND_TEST"):
				cycle.UpdateDemandStatus(demandFile, "AMEND_TEST", attempt, totalTokens)
				telemetry.RecordRunPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, "AMEND_TEST", "Erro detectado no teste da Etapa 1", planStats)
				runlog.PrintBanner("INTERVENÇÃO NECESSÁRIA — AMEND_TEST", "O GATEKEEPER identificou bug em um teste da Etapa 1. Revise .makercycle/state/DECISION.md.")
				runlog.Finish(3)

			case strings.Contains(decisionContent, "DECISION: ESCALATE_PLANNER"):
				cycle.UpdateDemandStatus(demandFile, "ESCALATE_PLANNER", attempt, totalTokens)
				telemetry.RecordRunPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, "ESCALATE_PLANNER", "Escalonado para revisão arquitetural", planStats)
				runlog.PrintBanner("CIRCUIT BREAKER — ESCALATE_PLANNER", "Falha estrutural ou limite atingido. Consulte .makercycle/state/DECISION.md.")
				runlog.Finish(4)

			case strings.Contains(decisionContent, "DECISION: RETRY_EXECUTION"):
				if !checksPassed {
					fmt.Println("\n[LOOP] Testes falharam na Etapa 4A. Reiniciando Etapa 3 (Make) com contexto limpo...")
				} else {
					fmt.Println("\n[LOOP] Apontamento de segurança ou qualidade semântica. Reiniciando Etapa 3 (Make)...")
				}
				continue

			default:
				cycle.UpdateDemandStatus(demandFile, "UNKNOWN_VERDICT", attempt, totalTokens)
				telemetry.RecordRunPlan(runID, stack.Name, demandFile, *maxAttempts, attempt, totalTokens, "UNKNOWN_VERDICT", "Veredito não reconhecido", planStats)
				runlog.Fatal("Veredito não reconhecido em .makercycle/state/DECISION.md.")
			}
		}
	}

	cycle.UpdateDemandStatus(demandFile, "CIRCUIT_BREAKER_TRIPPED", *maxAttempts, totalTokens)
	telemetry.RecordRunPlan(runID, stack.Name, demandFile, *maxAttempts, *maxAttempts, totalTokens, "CIRCUIT_BREAKER_TRIPPED", "Limite máximo de tentativas excedido", planStats)
	runlog.PrintBanner("CIRCUIT BREAKER ACIONADO",
		fmt.Sprintf("Limite de %d tentativas atingido | Gasto Total: %s", *maxAttempts, totalTokens.Format()))
	progress.Finish(cycle.ProgressError, "CIRCUIT_BREAKER_TRIPPED")
	runlog.Finish(1)
}
