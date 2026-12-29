package setupflow

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/agentskills"
	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/manualreview"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/runlog"
)

type InitOptions struct {
	DocsDir     string
	Agents      []core.AgentBinding // scout, planner, critic, maker, auditor, gatekeeper
	Force       bool
	ForceSkills bool
	InitSkills  bool // provisiona a skill do makercycle nas três ferramentas, mesmo sem as pastas
	JSONMetrics bool
	SetFlags    map[string]bool
	Reader      *bufio.Reader
	Steps       StepOptions

	// Assets embutidos no binário (go:embed só alcança arquivos sob o pacote que o declara).
	AgentsFS       fs.FS  // contratos dos agentes (.makercycle/agents)
	ModelsEnv      []byte // template de models.env
	AssistantSkill []byte // skill makercycle para assistentes de código
}

// buildScoutPrompt monta o prompt da Etapa 0 (SCOUT), compartilhado por -setup e -init.
func buildScoutPrompt(existingDocs, docsDir, detectedName string) string {
	sourceHint := existingDocs
	if sourceHint == "" {
		sourceHint = "Nenhuma documentação prévia informada (criar estrutura inicial em " + docsDir + "/)"
	}
	detectedHint := "(nenhuma)"
	if detectedName != "" {
		detectedHint = detectedName
	}
	return fmt.Sprintf(
		"Siga estritamente as instruções de @.makercycle/agents/00_SCOUT.md. "+
			"Documentação existente informada pelo usuário: '%s'. "+
			"Diretório oficial de saída para documentação: '%s/'. "+
			"Stack pré-detectada pelo CLI: '%s'. Valide ou corrija as chaves MC_STACK_NAME, MC_TEST_CMD, MC_TYPE_CMD e MC_LINT_CMD em .makercycle/config/project.env, preservando as demais chaves. "+
			"Analise a estrutura do código existente, leia a documentação informada e gere %s/PROJECT_CONTEXT.md e %s/demands/INDEX.md.",
		sourceHint, docsDir, detectedHint, docsDir, docsDir,
	)
}

// buildScoutPromptFor estende buildScoutPrompt com o banco de dados (MC_DATABASE) e, em projeto novo,
// com a instrução de gerar um PROJECT_CONTEXT.md inicial sem falhar por diretório vazio.
func buildScoutPromptFor(existingDocs, docsDir, detectedName, database string, greenfield bool) string {
	prompt := projectsetup.WithDatabaseContext(buildScoutPrompt(existingDocs, docsDir, detectedName), database)
	if !greenfield {
		return prompt
	}
	stack, db := detectedName, strings.TrimSpace(database)
	if stack == "" {
		stack = "(a definir)"
	}
	if db == "" {
		db = "(a definir)"
	}
	return prompt + fmt.Sprintf(" Projeto novo (greenfield): ainda não há código-fonte. Não falhe por diretório vazio: "+
		"gere %s/PROJECT_CONTEXT.md inicial estruturado (visão geral, stack, banco de dados, comandos de build/teste/lint e convenções) "+
		"com a stack '%s' e o banco de dados '%s' definidos.", docsDir, stack, db)
}

// runScoutAgent executa o SCOUT e valida que <docs>/PROJECT_CONTEXT.md foi gerado.
func RunScoutAgent(scout core.AgentBinding, docsDir, existingDocs, detectedName string, jsonMetrics bool) (core.TokenStats, error) {
	return RunScoutAgentWithFeedback(scout, docsDir, existingDocs, detectedName, jsonMetrics, "")
}

// runScoutAgentWithFeedback é o runScoutAgent com o feedback do revisor humano (modo -manual) anexado ao prompt.
func RunScoutAgentWithFeedback(scout core.AgentBinding, docsDir, existingDocs, detectedName string, jsonMetrics bool, feedback string) (core.TokenStats, error) {
	start := time.Now()
	prompt := manualreview.AppendFeedback(buildScoutPromptFor(existingDocs, docsDir, detectedName, projectsetup.CurrentDatabase(projectsetup.ProjectEnvPath, os.Getenv), projectsetup.IsGreenfieldProject(".")), feedback)
	stats, err := projectsetup.RunAgent(scout, prompt, jsonMetrics)
	if err != nil {
		return stats, fmt.Errorf("Falha na Etapa 0 (SCOUT): %w", err)
	}
	runlog.ReportTokens(scout, stats)
	cycle.NewStageTracker(os.Stdout).Finish("S0", time.Since(start), stats)

	contextPath := filepath.Join(docsDir, "PROJECT_CONTEXT.md")
	if info, statErr := os.Stat(contextPath); statErr != nil || info.IsDir() {
		return stats, fmt.Errorf("Etapa 0 terminou sem gerar %s. O SCOUT pode ter sido bloqueado por permissões (veja MC_SCOUT_ARGS em .makercycle/config/models.env) ou falhou ao gravar o arquivo.", contextPath)
	}
	if err := core.EnsureDocsStructureSection(contextPath, docsDir); err != nil {
		fmt.Printf("[AVISO] Não foi possível documentar a estrutura de pastas em %s: %v\n", contextPath, err)
		runlog.LogEvent("AVISO: falha ao documentar estrutura em %s: %v", contextPath, err)
	}
	return stats, nil
}

// initAuthError valida a autenticação como o fluxo principal (resolveAuthMode + validateAuthConfig).
func initAuthError() error {
	authMode, err := projectsetup.ResolveAuthMode(os.Getenv("MC_AUTH_MODE"))
	if err != nil {
		return err
	}
	projectKeys, keysErr := projectsetup.ReadProjectAPIKeys(projectsetup.ProjectEnvPath)
	if keysErr != nil {
		fmt.Printf("[AVISO] %v\n", keysErr)
	}
	return projectsetup.ValidateAuthConfig(authMode, projectsetup.ProjectAwareGetenv(projectKeys, os.Getenv))
}

// installInitSkills instala as skills ausentes (ou todas, com force) e devolve 1 se alguma falhar.
func installInitSkills(skills []string, npxOK, force bool) int {
	code := 0
	roots, lock := agentskills.CurrentSkillRoots()
	install := func(skill string) (out string, err error) {
		if !npxOK {
			return "", fmt.Errorf("npx ausente no PATH")
		}
		args := agentskills.SkillInstallArgs(skill)
		fmt.Printf("  -> npx %s\n", strings.Join(args, " "))
		runlog.LogEvent("Executando: npx %s", strings.Join(args, " "))
		core.WithSpinner("npx "+strings.Join(args, " "), func() { out, err = projectsetup.ExecCapture("npx", args) })
		fmt.Print(out)
		runlog.LogBlock("npx "+strings.Join(args, " "), out)
		return out, err
	}
	for _, r := range agentskills.EnsureSkills(skills, roots, lock, force, install) {
		switch r.Action {
		case "presente":
			fmt.Printf("  [OK]     %s já instalada\n", r.Skill)
		case "instalada":
			fmt.Printf("  [OK]     %s instalada/atualizada\n", r.Skill)
		default:
			fmt.Printf("  [FALHA]  %s: %v\n", r.Skill, r.Err)
			code = 1
		}
		runlog.LogEvent("Skill %s: %s (erro: %v)", r.Skill, r.Action, r.Err)
	}
	return code
}

// runInit inicializa o projeto: templates embutidos, models.env (herda da home), .gitignore,
// stack, skills e SCAN (SCOUT, quando há código).
func RunInit(opts InitOptions) {
	runlog.PrintBanner("MAKERCYCLE -init", "Templates, models.env, .gitignore, stack, skills e SCAN")
	code := 0

	home, _ := os.UserHomeDir()
	gp, err := projectsetup.GlobalModelsEnvPath(home)
	if err != nil {
		gp = ""
		fmt.Printf("[AVISO] Herança global de models.env desativada: %v\n", err)
	}

	sp, err := projectsetup.GlobalSecretsEnvPath(home)
	if err != nil {
		sp = ""
	}

	results, err := projectsetup.ProvisionInitAssets(projectsetup.InitPaths{Root: ".", DocsDir: opts.DocsDir, GlobalModelsEnv: gp, GlobalSecretsEnv: sp},
		opts.AgentsFS, opts.ModelsEnv, opts.Force)
	if err != nil {
		runlog.Fatal("Erro ao provisionar o projeto: %v", err)
	}

	runlog.StartRunLog(opts.DocsDir, "init")
	runlog.LogBlock("CABEÇALHO DA EXECUÇÃO (-init)", fmt.Sprintf("Data/Hora: %s\nDocs: %s/\nForce: %v\nForce skills: %v\n",
		time.Now().Format(time.RFC3339), opts.DocsDir, opts.Force, opts.ForceSkills))
	for _, r := range results {
		fmt.Printf("  [OK] %s (%s)\n", r.Path, r.Action)
		runlog.LogEvent("[OK] %s (%s)", r.Path, r.Action)
	}
	skillResults, skillErr := projectsetup.ProvisionAssistantSkill(".", opts.AssistantSkill, opts.InitSkills)
	for _, r := range skillResults {
		fmt.Printf("  [OK] %s (%s)\n", r.Path, r.Action)
		runlog.LogEvent("[OK] %s (%s)", r.Path, r.Action)
	}
	switch {
	case skillErr != nil:
		fmt.Printf("  [FALHA] SKILL.md do makercycle: %v\n", skillErr)
		runlog.LogEvent("FALHA SKILL.md do makercycle: %v", skillErr)
		code = 1
	case len(skillResults) == 0:
		// Forma curta equivalente: `npx skills add operafex/makercycle`. A dica usa -y para não pedir confirmação.
		msg := "[INFO] Nenhuma pasta .claude/, .gemini/ ou .agents/ encontrada — skill do makercycle não provisionada. Use makercycle -init -init-skills ou npx -y skills add operafex/makercycle."
		fmt.Println(msg)
		runlog.LogEvent("%s", msg)
	}
	if b, readErr := os.ReadFile(projectsetup.ModelsEnvPath); readErr == nil {
		if msg := projectsetup.ModelsEnvKeyWarning(projectsetup.APIKeysInModelsEnv(string(b))); msg != "" {
			fmt.Fprintln(projectsetup.YellowWriter(os.Stdout), msg)
		}
	}

	// project.env, models.env e secrets.env provisionados passam a valer para esta execução (flags explícitas prevalecem).
	if err := projectsetup.LoadEnvLayers(projectsetup.EnvLayerPaths); err != nil {
		fmt.Printf("[AVISO] %v\n", err)
	}
	agents := make([]core.AgentBinding, len(opts.Agents))
	for i, a := range opts.Agents {
		agents[i] = projectsetup.RefreshBindingFromEnv(a, os.Getenv, opts.SetFlags)
	}

	skills := projectsetup.InitSkillsToInstall(os.Environ())
	fmt.Println("\nBinários:")
	npxOK := false
	for _, b := range core.CheckBinaries(projectsetup.InitRequiredBinaries(agents, skills), exec.LookPath) {
		if b.Found {
			fmt.Printf("  [OK]     %s (%s)\n", b.Name, b.Path)
			runlog.LogEvent("[OK] binário %s (%s)", b.Name, b.Path)
			if b.Name == "npx" {
				npxOK = true
			}
		} else {
			fmt.Printf("  [AUSENTE] %s\n", b.Name)
			runlog.LogEvent("[AUSENTE] binário %s", b.Name)
			code = 1
		}
	}

	if len(skills) == 0 {
		msg := "[INFO] Nenhuma skill declarada (MC_*_SKILL) em models.env — instalação de skills ignorada."
		fmt.Println("\n" + msg)
		runlog.LogEvent("%s", msg)
	} else {
		fmt.Printf("\nSkills configuradas (%d): %s\n", len(skills), strings.Join(skills, ", "))
		runlog.LogEvent("Skills configuradas: %s", strings.Join(skills, ", "))
		if installInitSkills(skills, npxOK, opts.ForceSkills) != 0 {
			code = 1
		}
	}

	greenfield := projectsetup.IsGreenfieldProject(".")
	stackName := ""
	steps, stepsErr := RunSetupSteps(opts.Reader, os.Stdout, StepsInput{DocsDir: opts.DocsDir, Greenfield: greenfield,
		Options: opts.Steps, Deps: SetupGraphDeps})
	if stepsErr != nil {
		fmt.Printf("[FALHA] Configuração: %v\n", stepsErr)
		runlog.LogEvent("FALHA configuração: %v", stepsErr)
		code = 1
	} else if steps.StackOK {
		stackName = steps.Stack.Name
		runlog.LogEvent("STACK CONFIRMADA: %s (testes: %s)", steps.Stack.Name, steps.Stack.TestCmd)
	}

	switch {
	case greenfield: // o roteiro já escreveu o contexto inicial; não há o que escanear
	case !projectsetup.HasCodeFiles("."):
		msg := "[INFO] Nenhum arquivo de código encontrado — SCAN (SCOUT) não executado."
		fmt.Println("\n" + msg)
		runlog.LogEvent("%s", msg)
	default:
		if authErr := initAuthError(); authErr != nil {
			fmt.Printf("\n[AVISO] SCAN (SCOUT) não executado: %v. Configure as chaves e rode -setup.\n", authErr)
			runlog.LogEvent("AVISO: SCAN não executado: %v", authErr)
			code = 1
			break
		}
		scout := agents[0]
		runlog.PrintBanner("ETAPA 0: SCAN — SCOUT", fmt.Sprintf("Agente: %s (%s / %s)", scout.Alias, scout.Bin, scout.Model))
		contextPath := filepath.Join(opts.DocsDir, "PROJECT_CONTEXT.md")
		contextBefore, _ := os.ReadFile(contextPath)
		if _, err := RunScoutAgent(scout, opts.DocsDir, "", stackName, opts.JSONMetrics); err != nil {
			fmt.Printf("[FALHA] %v\n", err)
			runlog.LogEvent("FALHA SCAN: %v", err)
			code = 1
		} else if err := removeInitialContextMarker(contextPath, contextBefore); err != nil {
			fmt.Printf("[AVISO] Não foi possível atualizar %s: %v\n", contextPath, err)
		}
	}

	if code == 0 {
		runlog.PrintBanner("-init CONCLUÍDO", "Projeto pronto. Use makercycle -task \"...\" para iniciar uma demanda.")
	} else {
		runlog.PrintBanner("-init CONCLUÍDO COM PENDÊNCIAS", "Há binários ausentes, skills com falha ou SCAN pendente. Corrija e rode makercycle -init novamente.")
	}
	runlog.Finish(code)
}
