package compare

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/projectsetup"
)

// pausedReason marca a alternativa interrompida por cota, a única que continua no mesmo worktree.
const pausedReason = "pausada por cota"

var stateArtifacts = []string{"PLAN.md", "TEST_CASES.md", "SPEC_REVIEW.md", "VERIFY_REPORT.md", "SECURITY_REPORT.md", "DECISION.md"}

// childEnv é o ambiente do ciclo filho: o do pai, com a configuração congelada e o contexto da comparação.
func (s *session) childEnv(c Child) []string {
	drop := map[string]bool{ChildEnv: true}
	var frozen []string
	for _, k := range configKeys() {
		if v, ok := s.st.Config[k]; ok {
			drop[k] = true
			frozen = append(frozen, k+"="+v)
		}
	}
	var env []string
	for _, kv := range s.d.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !drop[name] {
			env = append(env, kv)
		}
	}
	return append(append(env, frozen...), c.EnvEntry())
}

func isWorktreeArg(a string) bool { return strings.HasPrefix(a, "-worktree=") }

// forwarded são os argumentos repassados; sem keepWorktree, -worktree não sobrepõe o isolamento forçado.
func (s *session) forwarded(keepWorktree bool) []string {
	var out []string
	for _, a := range s.st.ChildArgs {
		if keepWorktree || !isWorktreeArg(a) {
			out = append(out, a)
		}
	}
	return out
}

func (s *session) worktreeConfig() cycle.WorktreeConfig {
	cfg := cycle.WorktreeConfig{Enabled: true, Commit: s.st.BaseCommit, Dir: s.st.Config[worktreeDirKey]}
	for _, a := range s.st.Alternatives {
		if a.Worktree != "" { // os seguintes ficam ao lado do primeiro
			cfg.Dir = filepath.Dir(a.Worktree)
			break
		}
	}
	return cfg
}

var numericRunID = regexp.MustCompile(`^[0-9]+$`)

// createdFor informa se worktree tem o nome que PlanWorktree daria a uma das execuções. Um RunID não
// numérico só vem de adulteração e recusa a lista inteira.
func createdFor(worktree, topLevel string, runIDs []string) bool {
	found := false
	for _, id := range runIDs {
		if !numericRunID.MatchString(id) {
			return false
		}
		found = found || filepath.Base(worktree) == cycle.WorktreeDirName(topLevel, id)
	}
	return found
}

// openWorktree reaproveita o worktree da alternativa pausada ou cria um novo, sem nada das outras.
func (s *session) openWorktree(i int, runID string) (wt *cycle.WorktreeSession, args []string, err error) {
	a := &s.st.Alternatives[i]
	cfg := s.worktreeConfig()
	if a.Worktree != "" && projectsetup.IsDir(a.Worktree) {
		// Um COMPARE.json adulterado não pode apontar para outro worktree do usuário, que seria usado e removido.
		// AttachWorktree só lê; a conferência do nome vem antes de qualquer uso ou remoção.
		wt, err = cycle.AttachWorktree(cfg, s.d.MainDir, s.d.DocsDir, cycle.ResumeState{Worktree: a.Worktree, WorktreeBase: a.WorktreeBase})
		if err != nil {
			return nil, nil, err
		}
		if !createdFor(a.Worktree, wt.TopLevel, a.RunIDs) {
			return nil, nil, fmt.Errorf("COMPARE.json inválido: o worktree %s não foi criado para a alternativa %s", a.Worktree, a.Label)
		}
		if a.Reason == pausedReason {
			return wt, []string{"-resume", "-worktree=false"}, nil
		}
		// O processo morreu no meio: o worktree não tem um ponto de retomada confiável.
		if err := wt.Discard(); err != nil {
			return nil, nil, err
		}
	}
	a.RunIDs = nil
	if err := s.writeAlternativeDemand(i); err != nil {
		return nil, nil, err
	}
	if wt, err = cycle.PlanWorktree(cfg, s.d.MainDir, s.d.Home, s.d.DocsDir, runID); err != nil {
		return nil, nil, err
	}
	docs := filepath.ToSlash(s.d.DocsDir)
	skip := []string{".makercycle/state", path.Join(docs, "comparisons")}
	for j, other := range s.st.Alternatives {
		if j != i {
			skip = append(skip, s.alternativeDemandPath(other.Label))
		}
	}
	refs, err := wt.Open(s.st.Refs, skip...)
	if err != nil {
		return nil, nil, fmt.Errorf("criando o worktree da alternativa %s: %w", a.Label, err)
	}
	args = []string{"-demand", a.Demand, "-worktree=false"}
	for _, r := range refs {
		args = append(args, "-ref", r)
	}
	return wt, args, nil
}

func (s *session) discard(wt *cycle.WorktreeSession) {
	if err := wt.Discard(); err != nil {
		s.warn(fmt.Sprintf("não foi possível remover o worktree %s: %v", wt.Path, err))
	}
}

// runAlternative executa o ciclo, os testes finais e as simulações de uma alternativa.
func (s *session) runAlternative(i int) (*Outcome, error) {
	a := &s.st.Alternatives[i]
	runID := s.d.NewRunID()
	wt, args, err := s.openWorktree(i, runID)
	if err != nil {
		return stop(failed(err))
	}
	a.Status, a.Reason, a.Worktree, a.WorktreeBase = AltRunning, "", wt.Path, wt.BaseTree
	a.RunIDs = append(a.RunIDs, runID)
	s.phase(phaseAlternatives, "")
	if err := s.save(); err != nil {
		s.discard(wt)
		return stop(failed(err))
	}
	s.say("\n[COMPARAR] Alternativa %s (%d/%d): %s", a.Label, i+1, len(s.st.Alternatives), a.Name)

	child := Child{CompareID: s.st.CompareID, Alternative: a.Label, Role: RoleAlt, RunID: runID, MainDir: s.d.MainDir, Index: i + 1, Total: len(s.st.Alternatives)}
	code, err := s.d.RunCycle(s.ctx, CycleRequest{Dir: wt.WorkDir, Args: append(args, s.forwarded(false)...), Env: s.childEnv(child), Child: child})
	switch {
	case s.ctx.Err() != nil || code == exitInterrupted:
		s.discard(wt)
		return stop(s.interrupted())
	case err != nil:
		s.discard(wt)
		s.st.Status, s.st.Reason = StatusError, err.Error()
		return stop(failed(errors.Join(fmt.Errorf("ciclo da alternativa %s: %w", a.Label, err), s.save())))
	case code == exitQuota:
		a.Reason = pausedReason
		return stop(s.paused("alternativa "+a.Label, ""))
	}

	err = s.collect(i, wt, code)
	s.discard(wt)
	if s.ctx.Err() != nil {
		return stop(s.interrupted())
	}
	if err != nil {
		s.st.Status, s.st.Reason = StatusError, err.Error()
		return stop(failed(errors.Join(fmt.Errorf("resultado da alternativa %s: %w", a.Label, err), s.save())))
	}
	if err := s.save(); err != nil {
		return stop(failed(err))
	}
	return nil, nil
}

func hasLine(content, line string) bool {
	for _, l := range strings.Split(content, "\n") {
		if strings.TrimSpace(l) == line {
			return true
		}
	}
	return false
}

// collect lê as métricas, roda os testes finais e as simulações e copia os artefatos, nesta ordem.
func (s *session) collect(i int, wt *cycle.WorktreeSession, code int) error {
	a := &s.st.Alternatives[i]
	// O patch sai antes dos testes finais, que podem criar arquivos.
	patch, err := wt.Patch()
	if err != nil {
		return err
	}
	telemetryDir := under(s.d.MainDir, ".makercycle/telemetry")
	m, err := CollectRuns(filepath.Join(telemetryDir, "runs.csv"), filepath.Join(telemetryDir, "events.csv"), a.RunIDs)
	if err != nil {
		return err
	}
	m.ExitCode = code
	state := func(name string) string {
		c, _ := core.ReadFile(filepath.Join(wt.WorkDir, ".makercycle", "state", name)) // etapa não alcançada = vazio
		return c
	}
	files, added, removed, tests := PatchStats(string(patch))
	if prefix, err := filepath.Rel(wt.Path, wt.WorkDir); err == nil && prefix != "." {
		for n := range files {
			files[n] = strings.TrimPrefix(files[n], filepath.ToSlash(prefix)+"/")
		}
	}
	m.FilesChanged, m.LinesAdded, m.LinesRemoved, m.TestsAdded = len(files), added, removed, tests
	verify := state("VERIFY_REPORT.md")
	m.ChecksPassed = hasLine(verify, "ALL_CHECKS_PASSED: true")
	m.ForbiddenTouched = hasLine(verify, "FORBIDDEN_PATHS_TOUCHED: true")
	if report := state("SECURITY_REPORT.md"); report != "" {
		m.Findings = FindingsBySeverity(report)
	}
	m.OutOfScope, m.ScopeKnown = OutOfScope(files, state("PLAN.md"), s.d.DocsDir)

	tmp, err := os.MkdirTemp("", "makercycle-compare-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	a.FinalChecks, a.Simulations = nil, nil
	if code == 0 {
		a.Status, a.Reason = AltApproved, ""
		if err := s.runChecks(a, wt.WorkDir, tmp); err != nil {
			return err
		}
	} else {
		if m.Verdict == "" || m.Verdict == "QUOTA_PAUSED" {
			_, m.Verdict = cycle.ProgressExitOutcome(code)
		}
		a.Status, a.Reason = AltRejected, fmt.Sprintf("%s (código %d)", m.Verdict, code)
		s.say("[COMPARAR] Alternativa %s reprovada: %s", a.Label, a.Reason)
	}
	a.Metrics = m
	if err := s.copyArtifacts(a.Label, wt.WorkDir, tmp, patch); err != nil {
		return err
	}
	return s.returnDemand(a.Demand, wt.WorkDir)
}

// runChecks roda os testes finais e as simulações, iguais para todas as alternativas aprovadas.
func (s *session) runChecks(a *AltState, dir, logs string) error {
	secrets := append([]string{"ANTHROPIC_AUTH_TOKEN", "MC_OMNIROUTE_API_KEY", ChildEnv}, s.secrets...)
	env := FilteredEnv(s.d.Environ(), secrets)
	run := func(name, command, log string, into *[]CheckResult) error {
		if strings.TrimSpace(command) == "" || s.ctx.Err() != nil {
			return nil
		}
		s.say("[COMPARAR] %s de %s: %s", name, a.Label, command)
		r, err := RunCheck(s.ctx, dir, name, command, env, s.set.SimTimeout, filepath.Join(logs, filepath.FromSlash(log)))
		if err != nil {
			return err
		}
		*into = append(*into, r)
		return nil
	}
	for _, c := range [][2]string{{"testes", s.st.Config["MC_TEST_CMD"]}, {"tipos", s.st.Config["MC_TYPE_CMD"]}, {"lint", s.st.Config["MC_LINT_CMD"]}} {
		if err := run(c[0], c[1], "testes-finais.log", &a.FinalChecks); err != nil {
			return err
		}
	}
	for _, sim := range s.st.Simulations {
		if err := run(sim.Name, sim.Command, "simulacoes/"+sim.Name+".log", &a.Simulations); err != nil {
			return err
		}
	}
	return s.ctx.Err()
}

// copyArtifacts grava em <pasta>/<rótulo>/ os arquivos do ciclo, os logs das verificações e o patch.
func (s *session) copyArtifacts(label, workDir, logs string, patch []byte) error {
	dest := under(s.d.MainDir, s.st.Dir+"/"+label)
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	put := func(name string, data []byte) error { return writeFile(filepath.Join(dest, name), s.redact(data)) }
	if err := put("alt.patch", patch); err != nil {
		return err
	}
	copyIf := func(name, src string) error {
		data, err := os.ReadFile(src)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return put(name, data)
	}
	for _, name := range stateArtifacts {
		if err := copyIf(name, filepath.Join(workDir, ".makercycle", "state", name)); err != nil {
			return err
		}
	}
	cycleLogs, err := filepath.Glob(filepath.Join(workDir, s.d.DocsDir, "logs", "*.log"))
	if err != nil {
		return err
	}
	sort.Strings(cycleLogs) // o nome começa pela data: a ordem é a cronológica
	var joined []byte
	for _, p := range cycleLogs {
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		joined = append(joined, data...)
	}
	if len(cycleLogs) > 0 {
		if err := put("ciclo.log", joined); err != nil {
			return err
		}
	}
	return filepath.WalkDir(logs, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(logs, p)
		if err != nil {
			return err
		}
		return copyIf(rel, p)
	})
}
