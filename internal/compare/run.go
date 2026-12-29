package compare

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/knowledge"
	"github.com/operafex/makercycle/internal/projectsetup"
)

const (
	exitQuota       = cycle.ExitQuota
	exitAbort       = 6
	exitInterrupted = cycle.ExitInterrupted

	sourceExplicit  = "explicit"
	sourceObjective = "objective"
	sourceDefault   = "default"

	worktreeDirKey = "worktree_dir"
)

const altExample = `-alt "A: cache em Redis" -alt "B: LRU em memória"`

// session é uma invocação da comparação.
type session struct {
	ctx     context.Context
	d       Deps
	in      Input
	set     Settings
	st      State
	redact  func([]byte) []byte
	secrets []string // nomes definidos nos secrets.env
	tokens  core.TokenStats
}

func newSession(ctx context.Context, in Input, d Deps, set Settings) *session {
	values := map[string]string{}
	paths := []string{under(d.MainDir, projectsetup.SecretsEnvPath)}
	if global, err := projectsetup.GlobalSecretsEnvPath(d.Home); err == nil {
		paths = append([]string{global}, paths...)
	}
	for _, p := range paths {
		m, _ := projectsetup.MergeEnvLayers([]string{p}, nil) // arquivo ilegível já foi avisado na carga do ambiente
		for k, v := range m {
			values[k] = v
		}
	}
	s := &session{ctx: ctx, d: d, in: in, set: set}
	for k := range values {
		s.secrets = append(s.secrets, k)
	}
	fromEnv := NewRedactor(d.Getenv, s.secrets)
	fromFiles := NewRedactor(func(k string) string { return values[k] }, s.secrets)
	s.redact = func(b []byte) []byte { return fromFiles(fromEnv(b)) }
	return s
}

func (s *session) say(format string, args ...any) {
	fmt.Fprintln(s.d.Out, string(s.redact([]byte(fmt.Sprintf(format, args...)))))
}

func (s *session) warn(msg string) {
	s.st.Warnings = append(s.st.Warnings, msg)
	s.say("[AVISO] %s", msg)
}

// ask faz uma pergunta; ok=false quando a entrada terminou sem resposta (nunca vale como "sim"). Passa por
// PromptWithTimeoutFrom para aproveitar a leitura que um timeout anterior tenha deixado pendente no mesmo reader.
func (s *session) ask(format string, args ...any) (string, bool) {
	line, ok := projectsetup.PromptWithTimeoutFrom(s.d.In, s.d.Out, fmt.Sprintf(format, args...), math.MaxInt64)
	if !ok {
		fmt.Fprintln(s.d.Out)
	}
	return line, ok
}

func isYes(a string) bool { a = strings.ToLower(a); return a == "s" || a == "sim" || a == "y" }

func (s *session) asks() bool { return s.d.Interactive && !s.in.Yes }

func (s *session) phase(phase, line string) {
	s.st.Phase = phase
	if s.d.Progress != nil {
		s.d.Progress.SetPhase(phase, line)
	}
}

func (s *session) save() error { return SaveState(s.d.MainDir, s.st, s.redact) }

func handled(code int) Outcome { return Outcome{Handled: true, Code: code} }

func failed(err error) (Outcome, error) { return handled(1), err }

// interrupted registra o Ctrl-C ou SIGTERM; a comparação não é retomável.
func (s *session) interrupted() (Outcome, error) {
	s.st.Status, s.st.Reason = StatusError, "interrompida pelo usuário"
	if err := s.save(); err != nil {
		return handled(exitInterrupted), err
	}
	s.say("[COMPARAR] Interrompida; nenhum worktree de alternativa em uso foi mantido.")
	return handled(exitInterrupted), nil
}

// paused mantém o estado em "running" para o -resume.
func (s *session) paused(what, eta string) (Outcome, error) {
	if err := s.save(); err != nil {
		return failed(err)
	}
	if eta != "" {
		eta = " (" + eta + ")"
	}
	s.say("[COMPARAR] Cota esgotada em %s%s. Continue com: makercycle -resume", what, eta)
	return handled(exitQuota), nil
}

// sources lê as fontes de alternativas e objetivos na ordem de precedência.
func sources(mainDir, task, demandFile string, refs []string) ([]Source, error) {
	var out []Source
	if demandFile == "" && task != "" {
		out = append(out, Source{Name: "-task", Text: task, Inline: task})
	}
	for _, ref := range refs {
		content, err := core.ReadFile(under(mainDir, ref))
		if err != nil {
			return nil, fmt.Errorf("lendo a referência %s: %w", ref, err)
		}
		out = append(out, Source{Name: ref, Text: content, Inline: content})
	}
	if demandFile != "" {
		content, err := core.ReadFile(under(mainDir, demandFile))
		if err != nil {
			return nil, fmt.Errorf("lendo a demanda %s: %w", demandFile, err)
		}
		out = append(out, DemandSource(demandFile, content))
	}
	return out, nil
}

func firstSection(srcs []Source, titles ...string) string {
	for _, src := range srcs {
		if body, ok := Section(src.Text, titles...); ok && body != "" {
			return body
		}
	}
	return ""
}

// taskText é a tarefa sem as alternativas.
func taskText(task string, srcs []Source, demandFile string, max int) string {
	if demandFile != "" {
		for _, src := range srcs {
			if src.Name == demandFile {
				if body, ok := Section(src.Text, "Descrição Original"); ok && body != "" {
					task = body
				}
			}
		}
	}
	lines := parseLines(task)
	for i, l := range lines {
		if l.level > 0 && isOneOf(normalizeTitle(l.title), alternativeTitles) {
			task = joinLines(lines[:i])
			break
		}
	}
	return BaseTask(task, max)
}

func gitHead(dir string) (string, error) {
	cmd := exec.CommandContext(context.Background(), "git", "rev-parse", "--verify", "HEAD")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", errors.New("a comparação exige um repositório git com pelo menos um commit: rode makercycle -init, que oferece criá-lo em projeto novo")
	}
	return strings.TrimSpace(string(out)), nil
}

// ensureContract grava o contrato do COMPARATOR em projetos inicializados antes dele existir.
func (s *session) ensureContract() error {
	dst := under(s.d.MainDir, ContractPath)
	if projectsetup.IsFile(dst) {
		return nil
	}
	data, err := fs.ReadFile(s.d.AgentsFS, path.Join(projectsetup.EmbeddedAgentsDir, path.Base(ContractPath)))
	if err != nil {
		return fmt.Errorf("contrato do COMPARATOR: %w", err)
	}
	return writeFile(dst, data)
}

// Start detecta, confirma e executa a comparação. Handled=false devolve ao ciclo normal.
func Start(ctx context.Context, in Input, d Deps) (Outcome, error) {
	normal := Outcome{Task: in.Task}
	set, err := ResolveSettings(d.Getenv)
	if err != nil {
		return failed(err)
	}
	requested := in.Flags.requested()
	if !requested && (in.Flags.NoCompare || !set.Detect || in.StartStage > 1) {
		return normal, nil
	}
	srcs, err := sources(d.MainDir, in.Task, in.DemandFile, in.Refs)
	if err != nil {
		return failed(err)
	}
	if in.DemandFile != "" && IsDerivedDemand(srcs[len(srcs)-1].Text) {
		if requested {
			return failed(errors.New("esta demanda foi gerada por uma comparação e não pode abrir outra"))
		}
		return normal, nil
	}
	var flagAlts []Alternative
	if len(in.Flags.Alts) > 0 {
		if flagAlts, err = ParseAlternatives(in.Flags.Alts, set.MaxAlternatives); err != nil {
			return failed(err)
		}
	}
	det := ResolveAlternatives(flagAlts, srcs, set.MaxAlternatives)
	alts := det.Alternatives
	if !requested {
		if len(alts) == 0 {
			return normal, nil
		}
		if !in.Yes && !d.Interactive {
			return failed(fmt.Errorf("encontrei %d alternativas em %s e não há terminal para perguntar: use -compare para comparar (com -yes para não perguntar), ou -no-compare para rodar a demanda como está", len(alts), det.Source))
		}
	}

	s := newSession(ctx, in, d, set)
	section, origin := simulationsSection(srcs)
	sims, err := ParseSimulations(in.Flags.Sims, section, set.MaxSimulations)
	if err != nil {
		return failed(err)
	}
	if raw := orDefault(firstSection(srcs, "Critérios de decisão"), set.Criteria); raw != "" {
		if _, err := ExplicitWeights(raw, DefaultCriteria(len(sims) > 0)); err != nil {
			return failed(fmt.Errorf("critérios de decisão: %w", err))
		}
	}

	confirmed := false
	if !requested && s.asks() {
		action, chosen := s.askDetection(det)
		switch action {
		case detectionOne:
			return Outcome{Task: in.Task, Chosen: &chosen}, nil
		case detectionIgnore:
			return normal, nil
		case detectionAbort:
			return handled(exitAbort), nil
		}
		confirmed = true
	}

	base, err := gitHead(d.MainDir)
	if err != nil {
		return failed(err)
	}
	if len(alts) == 0 {
		missing := fmt.Errorf("nenhuma alternativa encontrada: informe %s ou declare uma seção \"## Alternativas\" na referência", altExample)
		if !d.Interactive {
			return failed(missing)
		}
		var ok bool
		if alts, sims, ok, err = s.guidedEntry(sims); err != nil {
			return failed(err)
		} else if !ok {
			return failed(missing)
		}
		det.Source = "entrada guiada"
	}
	fromFile := len(in.Flags.Sims) == 0 && origin != "" && origin != "-task" // "" = digitadas na entrada guiada
	switch {
	case len(in.Flags.Sims) > 0:
		origin = "-sim"
	case origin == "":
		origin = "entrada guiada"
	}
	if ok, err := s.confirmSimulations(sims, origin, fromFile); err != nil {
		return failed(err)
	} else if !ok {
		s.say("[COMPARAR] Nada foi executado.")
		return handled(exitAbort), nil
	}
	if det.Warning != "" {
		s.warn(det.Warning)
	}
	manual := in.Manual
	if manual && !d.Interactive {
		s.say("[AVISO] sem terminal: a comparação roda até o relatório e a decisão fica pendente (use makercycle -decide <rótulo>)")
	}
	if !confirmed {
		avg, runs := EstimateTokens(under(d.MainDir, ".makercycle/telemetry/runs.csv"))
		s.say("%s", EstimateLine(len(alts), avg, runs))
		if s.asks() {
			if a, _ := s.ask("Continuar? [s/N]: "); !isYes(a) {
				s.say("[COMPARAR] Nada foi executado.")
				return handled(exitAbort), nil
			}
		}
	}
	if err := s.ensureContract(); err != nil {
		return failed(err)
	}
	if dirty, err := knowledge.GitWorkspaceDirty(d.DocsDir); err == nil && dirty {
		s.warn("há alterações não commitadas: elas ficam fora de todas as alternativas, criadas a partir do HEAD")
	}

	task := taskText(in.Task, srcs, in.DemandFile, set.MaxAlternatives)
	now := d.Now()
	id := s.freeID(now.Format("2006-01-02") + "-" + core.Slugify(task))
	warnings := s.st.Warnings
	s.st = State{
		CompareID: id, Dir: path.Join(filepath.ToSlash(d.DocsDir), "comparisons", id), CreatedAt: now.Format("2006-01-02T15:04:05.000000000Z07:00"),
		BaseCommit: base, Task: task, Demand: in.DemandFile, Refs: in.Refs, DetectedFrom: det.Source,
		Config: s.config(), ChildArgs: in.ChildArgs, Simulations: sims, Warnings: warnings, Mode: "auto",
		ComparisonGoal: orDefault(strings.TrimSpace(in.Flags.Goal), firstSection(srcs, "Objetivo da comparação")),
		CompareOnly:    in.Flags.CompareOnly || !set.Final, Status: StatusRunning, CompareRunID: d.NewRunID(),
	}
	if manual {
		s.st.Mode = "manual"
	}
	for _, a := range alts {
		s.st.Alternatives = append(s.st.Alternatives, AltState{Alternative: a, Status: AltPending})
	}
	o, err := s.execute()
	o.Task = in.Task
	return o, err
}

func (s *session) freeID(id string) string {
	candidate := id
	for i := 2; ; i++ {
		if _, err := os.Lstat(under(s.d.MainDir, path.Join(filepath.ToSlash(s.d.DocsDir), "comparisons", candidate))); errors.Is(err, fs.ErrNotExist) {
			return candidate
		}
		candidate = id + "-" + strconv.Itoa(i)
	}
}

// configKeys é a lista fechada de chaves sem segredo, iguais para todas as alternativas.
func configKeys() []string {
	keys := []string{"MC_PLAN_EFFORT", "MC_PLAN_MAX_FILES", "MC_GRAPH_ENABLED", "MC_GRAPH_BIN", "MC_GRAPH_ARGS", "MC_KNOWLEDGE_GRAPH_ENABLED",
		"MC_KNOWLEDGE_GRAPH_BIN", "MC_KNOWLEDGE_GRAPH_ARGS", "MC_MAX_ATTEMPTS", "MC_FORBIDDEN_PATHS", "MC_UI_SKILL", "MC_DATABASE", "MC_AUTH_MODE",
		"MC_STACK_NAME", "MC_TEST_CMD", "MC_TYPE_CMD", "MC_LINT_CMD"}
	for _, alias := range []string{"SCOUT", "PLANNER", "CRITIC", "MAKER", "AUDITOR", "GATEKEEPER", "COMPARATOR"} {
		for _, field := range []string{"BIN", "MODEL", "ARGS", "SKILL"} {
			keys = append(keys, "MC_"+alias+"_"+field)
		}
	}
	return keys
}

func (s *session) config() map[string]string {
	c := map[string]string{}
	for _, k := range configKeys() {
		if v := strings.TrimSpace(s.d.Getenv(k)); v != "" {
			c[k] = v
		}
	}
	for k, v := range map[string]string{"MC_STACK_NAME": s.d.Stack.Name, "MC_TEST_CMD": s.d.Stack.TestCmd, "MC_TYPE_CMD": s.d.Stack.TypeCmd, "MC_LINT_CMD": s.d.Stack.LintCmd} {
		if v != "" {
			c[k] = v
		}
	}
	if s.in.MaxAttempts > 0 {
		c["MC_MAX_ATTEMPTS"] = strconv.Itoa(s.in.MaxAttempts)
	}
	if s.in.WorktreeDir != "" {
		c[worktreeDirKey] = s.in.WorktreeDir
	}
	return c
}

func (s *session) maxAttempts() int {
	n, _ := strconv.Atoi(s.st.Config["MC_MAX_ATTEMPTS"])
	return n
}

// execute continua a comparação a partir do que o estado já tem.
func (s *session) execute() (Outcome, error) {
	s.st.Status = StatusRunning
	if err := s.save(); err != nil {
		return failed(err)
	}
	if s.st.WeightsSource == "" {
		if o, err := s.resolveWeights(); o != nil || err != nil {
			return deref(o), err
		}
	}
	for i := range s.st.Alternatives {
		if a := s.st.Alternatives[i]; a.Status == AltApproved || a.Status == AltRejected {
			continue
		}
		if s.ctx.Err() != nil {
			return s.interrupted()
		}
		if o, err := s.runAlternative(i); o != nil || err != nil {
			return deref(o), err
		}
	}
	if s.ctx.Err() != nil {
		return s.interrupted()
	}
	if len(s.eligible()) == 0 {
		return s.noWinner()
	}
	if o, err := s.diagnose(""); o != nil || err != nil {
		return deref(o), err
	}
	return s.decision()
}

func deref(o *Outcome) Outcome {
	if o == nil {
		return handled(1)
	}
	return *o
}

func stop(o Outcome, err error) (*Outcome, error) { return &o, err }

func (s *session) eligible() []string {
	var out []string
	for _, a := range s.st.Alternatives {
		if a.Status == AltApproved {
			out = append(out, a.Label)
		}
	}
	return out
}

// resolveWeights define os pesos antes dos ciclos: explícitos, derivados do objetivo ou padrão.
func (s *session) resolveWeights() (*Outcome, error) {
	srcs, err := sources(s.d.MainDir, s.st.Task, s.st.Demand, s.st.Refs)
	if err != nil {
		return stop(failed(err))
	}
	s.phase(phaseObjective, "")
	base := DefaultCriteria(len(s.st.Simulations) > 0)
	context, _ := core.ReadFile(under(s.d.MainDir, s.d.DocsDir+"/PROJECT_CONTEXT.md")) // arquivo opcional
	objective := ObjectiveText(srcs, context)
	s.st.Weights, s.st.WeightsSource, s.st.Objective = base, sourceDefault, clip(objective, 300)

	if raw := orDefault(firstSection(srcs, "Critérios de decisão"), s.set.Criteria); raw != "" {
		weights, err := ExplicitWeights(raw, base)
		if err != nil {
			return stop(failed(fmt.Errorf("critérios de decisão: %w", err)))
		}
		s.st.Weights, s.st.WeightsSource = weights, sourceExplicit
		return nil, nil
	}
	if objective == "" && s.st.ComparisonGoal == "" {
		s.say("[COMPARAR] sem objetivo declarado: pesos padrão")
		return nil, nil
	}
	s.st.Weights, s.st.WeightsSource = base, ""
	var weights []Criterion
	summary := ""
	quota, invalid := s.askComparator(WeightsPath, weightsPrompt(s.st, objective), func(content string) (err error) {
		weights, summary, err = ParseWeightsReply(content, base)
		return err
	})
	switch {
	case quota != nil:
		return stop(s.paused("pesos pelo objetivo", quota.ETA))
	case s.ctx.Err() != nil:
		return stop(s.interrupted())
	case invalid != nil:
		s.st.WeightsSource = sourceDefault
		s.warn("o COMPARATOR não devolveu pesos válidos (" + invalid.Error() + "): usando os pesos padrão")
		return nil, nil
	}
	s.st.Weights, s.st.WeightsSource, s.st.Objective = weights, sourceObjective, summary
	s.reviewWeights(base)
	return nil, s.save()
}
