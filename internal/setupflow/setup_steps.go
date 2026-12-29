package setupflow

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/runlog"
)

// StepOptions são as escolhas vindas da linha de comando do -setup/-init.
type StepOptions struct {
	AssumeYes       bool
	Stack, Database string          // valores de -stack e -db
	Exec            map[string]bool // opções de execução dadas por flag, por chave MC_*
	Home            string
	SelectStack     bool
}

// StepsInput é o que o roteiro precisa saber do comando que o chama.
type StepsInput struct {
	DocsDir, ExistingDocs string
	Greenfield            bool
	Options               StepOptions
	Deps                  GraphInstallerDeps
}

// StepsResult resume o roteiro. Changed traz as chaves de project.env criadas ou alteradas.
type StepsResult struct {
	Stack            core.StackConfig
	StackOK          bool
	Database         string
	Pending, Changed []string
}

func stepTitle(out io.Writer, n int, title string) {
	fmt.Fprintf(out, "\n[%d/5] %s\n", n, title)
}

// emptyReader responde EOF a qualquer pergunta: vale o padrão de cada uma (modo -yes).
func emptyReader() *bufio.Reader { return bufio.NewReader(strings.NewReader("")) }

// RunSetupSteps é o roteiro comum do -setup e do -init: stack, banco, git e execução, chaves e resumo.
// Em projeto novo também escreve o contexto inicial. Só devolve erro em falha real de gravação.
func RunSetupSteps(reader *bufio.Reader, out io.Writer, in StepsInput) (StepsResult, error) {
	var res StepsResult
	before, err := readEnvFile(projectsetup.ProjectEnvPath)
	if err != nil {
		return res, err
	}
	answers := reader
	if in.Options.AssumeYes {
		answers = emptyReader()
	}

	stepTitle(out, 1, "Stack")
	if err := stackStep(answers, out, in, before, &res); err != nil {
		return res, err
	}
	stepTitle(out, 2, "Banco de dados")
	if err := databaseStep(reader, out, in.Options, &res); err != nil {
		return res, err
	}

	stepTitle(out, 3, "Git e execução")
	gitStep(reader, out, in, &res)
	cfg := ExecOptionsConfig{EnvPath: projectsetup.ProjectEnvPath, ModelsEnvPath: projectsetup.ModelsEnvPath,
		Greenfield: in.Greenfield, AssumeYes: in.Options.AssumeYes, Flags: in.Options.Exec, Git: InspectGit("."),
		ForbiddenDirs: ForbiddenDirsIn("."), Deps: in.Deps, Timeout: projectsetup.DefaultPromptTimeout}
	if !in.Greenfield {
		cfg.Metrics = MeasureProject(".", DefaultMetricsLimits, time.Now)
	}
	execRes, err := RunExecOptions(reader, out, cfg)
	if err != nil {
		return res, err
	}
	res.Pending = append(res.Pending, execRes.Warnings...)
	// Depois do git: o contexto inicial fica fora do primeiro commit.
	if in.Greenfield {
		if _, err := WriteInitialContext(in.DocsDir, res.Stack, res.Database); err != nil {
			return res, fmt.Errorf("gravando o contexto inicial: %w", err)
		}
	}

	stepTitle(out, 4, "Chaves globais")
	keysStep(reader, out, in.Options)

	stepTitle(out, 5, "Resumo")
	after, err := readEnvFile(projectsetup.ProjectEnvPath)
	if err != nil {
		return res, err
	}
	summarize(out, in.Greenfield, before, after, &res)
	return res, nil
}

func stackStep(reader *bufio.Reader, out io.Writer, in StepsInput, before map[string]string, res *StepsResult) error {
	envPath := projectsetup.ProjectEnvPath
	existing := in.ExistingDocs
	if existing == "" {
		existing = before["MC_EXISTING_DOCS"]
	}
	writeDocs := func(extra map[string]string) error {
		updates := map[string]string{"MC_DOCS_DIR": in.DocsDir, "MC_EXISTING_DOCS": existing}
		for k, v := range extra {
			updates[k] = v
		}
		_, err := projectsetup.UpdateProjectEnv(envPath, updates)
		return err
	}
	use := func(s core.StackConfig) {
		res.Stack, res.StackOK = s, true
	}
	warnBinaries := func(s core.StackConfig) {
		for _, w := range projectsetup.CheckStackBinaries(s, in.Deps.LookPath) {
			fmt.Fprintln(out, w)
		}
	}

	if preset, ok := projectsetup.StackPresetByFlag(in.Options.Stack); ok {
		updates := projectsetup.StackEnvValues(preset.StackConfig())
		updates["MC_BUILD_CMD"] = preset.BuildCmd
		if err := writeDocs(updates); err != nil {
			return err
		}
		fmt.Fprintf(out, "[STACK] Definida por -stack: %s\n", preset.Name)
		warnBinaries(preset.StackConfig())
		use(preset.StackConfig())
		return nil
	}

	saved, loadErr := projectsetup.LoadProjectStack(envPath)
	switch {
	case loadErr == nil && !in.Options.SelectStack:
		fmt.Fprintf(out, "[STACK] atual: %s\n", saved.Name)
		if err := writeDocs(nil); err != nil {
			return err
		}
		use(saved)
		return nil
	case in.Options.SelectStack:
		s, err := projectsetup.SelectStack(reader, out, envPath)
		if errors.Is(err, projectsetup.ErrStackNotSelected) {
			fmt.Fprintln(out, "[STACK] A stack fica para depois.")
			return writeDocs(nil)
		}
		if err != nil {
			return err
		}
		if err := writeDocs(projectsetup.StackEnvValues(s)); err != nil {
			return err
		}
		warnBinaries(s)
		use(s)
		return nil
	case in.Options.AssumeYes: // aceita a detecção sem exibir pergunta
		cands := projectsetup.DetectStackCandidates(".")
		if len(cands) == 0 || cands[0].Stack.TestCmd == "" {
			fmt.Fprintln(out, "[STACK] Sem stack com comando de testes detectada: a escolha fica para depois.")
			return writeDocs(nil)
		}
		chosen := cands[0].Stack
		fmt.Fprintf(out, "[STACK] Detectada: %s (%s) | testes: %s\n", chosen.Name, cands[0].Source, chosen.TestCmd)
		updates := projectsetup.StackEnvValues(chosen)
		if len(cands) > 1 {
			var others []string
			for _, c := range cands[1:] {
				others = append(others, c.Stack.Name)
			}
			updates["MC_STACK_ALTERNATIVES"] = strings.Join(others, ", ")
		}
		if err := writeDocs(updates); err != nil {
			return err
		}
		warnBinaries(chosen)
		use(chosen)
		return nil
	}

	s, ok, err := projectsetup.ConfirmSetupStack(reader, out, envPath, ".", in.DocsDir, existing)
	if err != nil {
		return err
	}
	if ok {
		use(s)
	}
	return nil
}

func databaseStep(reader *bufio.Reader, out io.Writer, opts StepOptions, res *StepsResult) error {
	envPath := projectsetup.ProjectEnvPath
	if value, ok := projectsetup.DatabaseByFlag(opts.Database); ok {
		saved := projectsetup.CurrentDatabase(envPath, nil)
		if _, err := projectsetup.UpdateProjectEnv(envPath, map[string]string{"MC_DATABASE": value}); err != nil {
			return err
		}
		// O valor antigo do project.env já foi carregado no ambiente: o SCOUT deve ver o novo.
		if saved != "" && os.Getenv("MC_DATABASE") == saved {
			if err := os.Setenv("MC_DATABASE", value); err != nil {
				return err
			}
		}
		fmt.Fprintf(out, "[DB] Definido por -db: %s\n", projectsetup.DatabaseLabel(value))
		res.Database = value
		return nil
	}
	if current := projectsetup.CurrentDatabase(envPath, os.Getenv); current != "" {
		fmt.Fprintf(out, "[DB] atual: %s\n", projectsetup.DatabaseLabel(current))
		res.Database = current
		return nil
	}
	var err error
	if opts.AssumeYes {
		res.Database, err = projectsetup.DecideDatabase(out, envPath, res.Stack.Name)
	} else {
		res.Database, err = projectsetup.ChooseDatabase(reader, out, envPath, res.Stack.Name, "", projectsetup.DefaultPromptTimeout)
	}
	return err
}

// gitStep cria o git em projeto novo; com código, só informa o que falta (um commit apenas da configuração
// criaria um HEAD sem o código, e o worktree nasceria vazio).
func gitStep(reader *bufio.Reader, out io.Writer, in StepsInput, res *StepsResult) {
	if in.Greenfield {
		if in.Options.AssumeYes {
			reader = nil
		}
		git := RunGitSetup(reader, out, in.DocsDir, projectsetup.DefaultPromptTimeout)
		if git.Pending != "" {
			res.Pending = append(res.Pending, git.Pending)
		}
		return
	}
	st := InspectGit(".")
	var msg string
	switch {
	case !st.Available:
		msg = "git não está no PATH: " + gitUnavailable
	case !st.Repo:
		msg = "Projeto com código e sem git: crie o repositório e faça um commit para habilitar worktree, mapa de impacto e caminhos proibidos"
	case !st.HasHead:
		msg = "O repositório ainda não tem commits: faça o primeiro para habilitar worktree, mapa de impacto e caminhos proibidos"
	default:
		fmt.Fprintln(out, "[GIT] Repositório git pronto.")
		return
	}
	fmt.Fprintf(out, "[GIT] %s\n", msg)
	res.Pending = append(res.Pending, msg)
}

// keysStep oferece exportar as chaves de API do projeto para a home. Falha é aviso; só nomes na tela.
func keysStep(reader *bufio.Reader, out io.Writer, opts StepOptions) {
	warn := func(err error) {
		fmt.Fprintf(out, "[AVISO] Chaves globais não foram salvas: %v\n", err)
		runlog.LogEvent("AVISO: chaves globais não foram salvas: %v", err)
	}
	all, _, err := projectsetup.CompareGlobalAPIKeys(projectsetup.SecretsEnvPath, "")
	if err != nil {
		warn(err)
		return
	}
	if len(all) == 0 {
		fmt.Fprintln(out, "[CHAVES] Nenhuma chave de API no projeto.")
		return
	}
	global, err := projectsetup.GlobalSecretsEnvPath(opts.Home)
	if err != nil {
		warn(err)
		return
	}
	missing, different, err := projectsetup.CompareGlobalAPIKeys(projectsetup.SecretsEnvPath, global)
	if err != nil {
		warn(err)
		return
	}
	pending := map[string]bool{}
	for _, n := range append(missing, different...) {
		pending[n] = true
	}
	var names []string
	for _, n := range projectsetup.ProviderAPIKeyNames {
		if pending[n] {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		fmt.Fprintln(out, "[CHAVES] As chaves do projeto já estão em ~/.makercycle/config/secrets.env.")
		return
	}
	if opts.AssumeYes {
		fmt.Fprintln(out, projectsetup.SaveGlobalKeysHint(names))
		return
	}
	answer, _ := projectsetup.AskValid(reader, out,
		fmt.Sprintf("[CHAVES] Salvar as chaves (%s) em ~/.makercycle/config/secrets.env para reutilizar em outros projetos? [s/N]: ", strings.Join(names, ", ")),
		"s ou n", projectsetup.DefaultPromptTimeout, func(a string) bool { return isOneOf(a, "", "s", "n") })
	if !strings.EqualFold(answer, "s") {
		fmt.Fprintln(out, "[CHAVES] Nada foi exportado.")
		return
	}
	saved, err := projectsetup.SaveGlobalAPIKeys(projectsetup.SecretsEnvPath, global, false)
	if err != nil {
		warn(err)
		return
	}
	fmt.Fprintf(out, "[CHAVES] %s\n", saved.Summary())
	runlog.LogEvent("CHAVES: %s", saved.Summary())
}

// summarize imprime e registra no log as chaves gravadas, as pendências e o próximo comando.
func summarize(out io.Writer, greenfield bool, before, after map[string]string, res *StepsResult) {
	isKey := map[string]bool{}
	for _, k := range projectsetup.ProviderAPIKeyNames {
		isKey[k] = true
	}
	for k, v := range after {
		if old, ok := before[k]; !isKey[k] && (!ok || old != v) {
			res.Changed = append(res.Changed, k)
		}
	}
	sort.Strings(res.Changed)

	var b strings.Builder
	if len(res.Changed) == 0 {
		b.WriteString("Nenhuma chave alterada em " + projectsetup.ProjectEnvPath + "\n")
	} else {
		b.WriteString("Gravado em " + projectsetup.ProjectEnvPath + ":\n")
		for _, k := range res.Changed {
			fmt.Fprintf(&b, "  %s=\"%s\"\n", k, after[k])
		}
	}
	if names := apiKeyNamesIn(after); len(names) > 0 {
		fmt.Fprintf(&b, "Chaves de API em project.env (mova para %s): %s\n", projectsetup.SecretsEnvPath, strings.Join(names, ", "))
	}
	pending := res.Pending
	if !res.StackOK {
		pending = append(pending, "Stack não escolhida: rode de novo com -stack go (ou outro preset) ou use -select-stack na primeira tarefa")
	}
	if len(pending) > 0 {
		b.WriteString("Pendências:\n")
		for _, p := range pending {
			b.WriteString("  - " + p + "\n")
		}
	}
	res.Pending = pending

	name := ""
	if res.StackOK {
		name = res.Stack.Name
	}
	switch {
	case greenfield:
		fmt.Fprintf(&b, "Primeira demanda:\n  %s\n", FirstTaskCommand(name, res.Database))
		b.WriteString("O projeto está vazio: a primeira demanda monta a base e a infraestrutura de testes que as próximas verificações vão usar.\n")
	case res.StackOK:
		b.WriteString("Próximo passo: makercycle -task \"...\"\n")
	default:
		b.WriteString("Próximo passo: makercycle -select-stack -task \"...\"\n")
	}
	fmt.Fprint(out, b.String())
	runlog.LogBlock("RESUMO DO SETUP", b.String())
}

// removeInitialContextMarker tira o marcador quando o SCOUT reescreveu o contexto inicial.
func removeInitialContextMarker(path string, before []byte) error {
	after, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(before), InitialContextMarker) || string(after) == string(before) {
		return nil
	}
	cleaned := strings.ReplaceAll(strings.ReplaceAll(string(after), InitialContextMarker+"\n", ""), InitialContextMarker, "")
	if cleaned == string(after) {
		return nil
	}
	return core.WriteFileAtomic(path, []byte(cleaned), 0o644)
}
