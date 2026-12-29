package compare

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/telemetry"
)

// show imprime o resumo do terminal.
func (s *session) show() {
	fmt.Fprint(s.d.Out, string(s.redact([]byte(TerminalSummary(s.st)))))
}

// pending encerra com a decisão em aberto; a última linha é o comando que a conclui.
func (s *session) pending() (Outcome, error) {
	s.st.Status = StatusAwaiting
	s.phase(phaseDecision, "")
	if err := s.save(); err != nil {
		return failed(err)
	}
	s.say("Decisão pendente. Para implementar a recomendada: makercycle -decide %s", strings.Join(s.st.Verdict.Labels, "+"))
	return handled(0), nil
}

// decision segue o veredito no automático ou pergunta no manual.
func (s *session) decision() (Outcome, error) {
	s.show()
	switch {
	case s.st.CompareOnly || (s.st.Mode == "manual" && !s.d.Interactive):
		return s.pending()
	case s.st.Mode == "manual":
		return s.prompt()
	}
	return s.final(s.st.Verdict.Labels, "auto")
}

func (s *session) decisionQuestion() string {
	winner, _ := findAlt(s.st, s.st.Winner)
	choices := make([]string, len(s.st.Alternatives))
	for i, a := range s.st.Alternatives {
		choices[i] = fmt.Sprintf("[%d] %s", i+1, a.Label)
	}
	combination := ""
	if s.st.Verdict.Kind == VerdictCombination {
		combination = " | [m] combinação " + strings.Join(s.st.Verdict.Labels, "+")
	}
	return fmt.Sprintf("[DECISÃO] Recomendação: %s (%s/100, margem %s). [Enter]/c implementa a recomendada | %s escolhe outra%s | [r] refaz a comparação com feedback | [s] decide depois | [q] aborta: ",
		strings.Join(s.st.Verdict.Labels, "+"), number(winner.Total), number(s.st.Margin), strings.Join(choices, "  "), combination)
}

// prompt é a decisão manual.
func (s *session) prompt() (Outcome, error) {
	s.phase(phaseDecision, "")
	for {
		answer, ok := s.ask("%s", s.decisionQuestion())
		if !ok {
			return s.pending()
		}
		switch key := strings.ToLower(answer); key {
		case "", "c":
			return s.final(s.st.Verdict.Labels, "user")
		case "m":
			if s.st.Verdict.Kind == VerdictCombination {
				return s.final(s.st.Verdict.Labels, "user")
			}
		case "r":
			feedback, ok := s.ask("Feedback para o COMPARATOR (uma linha): ")
			if !ok {
				return s.pending()
			}
			if o, err := s.diagnose(feedback); o != nil || err != nil {
				return deref(o), err
			}
			s.show()
			continue
		case "s":
			return s.pending()
		case "q":
			s.st.Status, s.st.Reason = StatusError, "abortada pelo usuário na decisão"
			if err := s.save(); err != nil {
				return failed(err)
			}
			s.record("ABORTED", "abortada na decisão; vencedor="+s.st.Winner)
			return handled(exitAbort), nil
		default:
			k, err := strconv.Atoi(key)
			if err != nil || k < 1 || k > len(s.st.Alternatives) {
				break
			}
			a := s.st.Alternatives[k-1]
			if a.Status != AltApproved {
				if c, _ := s.ask("A alternativa %s não passou no GATE (%s). Implementar mesmo assim? [s/N]: ", a.Label, a.Reason); !isYes(c) {
					continue
				}
			}
			return s.final([]string{a.Label}, "user")
		}
		s.say("[AVISO] Resposta inválida %q", answer)
	}
}

// final registra a decisão e roda o ciclo da escolha no workspace principal.
func (s *session) final(labels []string, by string) (Outcome, error) {
	s.st.Chosen, s.st.DecisionBy, s.st.Status = labels, by, StatusDecided
	if err := s.save(); err != nil {
		return failed(err)
	}
	return s.runFinal(false)
}

// worktreeEnabled informa se o ciclo final usará worktree (flag explícita ou configuração do projeto).
func (s *session) worktreeEnabled() bool {
	v := s.d.Getenv("MC_ISOLATE_WORKTREE")
	for _, a := range s.st.ChildArgs {
		if isWorktreeArg(a) {
			v = strings.TrimPrefix(a, "-worktree=")
		}
	}
	on, err := strconv.ParseBool(strings.ToLower(strings.TrimSpace(v)))
	return err == nil && on
}

func (s *session) runFinal(resume bool) (Outcome, error) {
	args := []string{"-resume"}
	if !resume {
		refs, err := s.writeFinalDemand()
		if err != nil {
			return failed(err)
		}
		args = []string{"-demand", s.st.FinalDemand}
		for _, r := range refs {
			args = append(args, "-ref", r)
		}
		if dir := s.st.Config[worktreeDirKey]; dir != "" && s.worktreeEnabled() {
			args = append(args, "-worktree-dir="+dir)
		}
	}
	label := strings.Join(s.st.Chosen, "+")
	runID := s.d.NewRunID()
	s.st.Status, s.st.FinalRunIDs = StatusFinalCycle, append(s.st.FinalRunIDs, runID)
	s.phase(phaseFinal, "[FINAL] ciclo de "+label)
	if err := s.save(); err != nil {
		return failed(err)
	}
	s.say("\n[COMPARAR] Ciclo final de %s no workspace principal", label)
	child := Child{CompareID: s.st.CompareID, Alternative: label, Role: RoleFinal, RunID: runID, MainDir: s.d.MainDir}
	code, err := s.d.RunCycle(s.ctx, CycleRequest{Dir: s.d.MainDir, Args: append(args, s.forwarded(true)...), Env: s.childEnv(child), Child: child})
	if s.ctx.Err() != nil || code == exitInterrupted {
		return s.interrupted()
	}
	if err != nil {
		s.st.Status = StatusAwaiting
		return failed(errors.Join(fmt.Errorf("ciclo final: %w", err), s.save()))
	}
	s.st.FinalExitCode = code
	switch code {
	case 0:
		s.st.Status = StatusDone
	case exitQuota:
		s.say("[COMPARAR] Cota esgotada no ciclo final. Continue com: makercycle -resume")
	default:
		s.st.Status = StatusAwaiting
		s.say("[COMPARAR] O ciclo final terminou com código %d. A comparação continua registrada: tente de novo ou escolha outra com makercycle -decide <rótulo>", code)
	}
	if err := s.save(); err != nil {
		return failed(err)
	}
	return handled(code), nil
}

// restore monta a sessão de uma comparação já gravada.
func restore(ctx context.Context, in Input, d Deps, st State) (*session, error) {
	set, err := ResolveSettings(d.Getenv)
	if err != nil {
		return nil, err
	}
	s := newSession(ctx, in, d, set)
	s.st = st
	if s.st.Config == nil {
		s.st.Config = map[string]string{}
	}
	return s, nil
}

func labelsList(st State) string {
	var out []string
	for _, a := range st.Alternatives {
		out = append(out, a.Label)
	}
	return strings.Join(out, ", ")
}

// Decide implementa a escolha feita depois, sobre uma comparação pendente.
func Decide(ctx context.Context, in Input, d Deps) (Outcome, error) {
	docs := under(d.MainDir, d.DocsDir)
	st, err := FindAwaiting(docs, in.Flags.CompareID)
	if err != nil {
		if all := allStates(docs); len(all) > 0 {
			err = fmt.Errorf("%w. Rótulos da comparação mais recente (%s): %s", err, all[0].CompareID, labelsList(all[0]))
		}
		return failed(err)
	}
	var labels []string
	for _, want := range strings.Split(in.Flags.Decide, "+") {
		found := ""
		for _, a := range st.Alternatives {
			if strings.EqualFold(a.Label, strings.TrimSpace(want)) {
				found = a.Label
			}
		}
		if found == "" {
			return failed(fmt.Errorf("-decide: rótulo %q inexistente em %s; válidos: %s", want, st.CompareID, labelsList(st)))
		}
		labels = append(labels, found)
	}
	if len(labels) > 1 {
		verdict := map[string]bool{}
		for _, l := range st.Verdict.Labels {
			verdict[l] = true
		}
		same := st.Verdict.Kind == VerdictCombination && len(labels) == len(verdict)
		for _, l := range labels {
			same = same && verdict[l]
		}
		if !same {
			return failed(fmt.Errorf("-decide %s: a combinação só vale quando é o veredito da comparação; válidos: %s", in.Flags.Decide, labelsList(st)))
		}
		labels = st.Verdict.Labels
	} else if a, _ := findAlt(st, labels[0]); a.Status != AltApproved && !in.Yes {
		return failed(fmt.Errorf("a alternativa %s não passou no GATE (%s); para implementá-la mesmo assim, repita com -yes", a.Label, a.Reason))
	}
	if err := validState(st, d.DocsDir); err != nil {
		return failed(err)
	}
	s, err := restore(ctx, in, d, st)
	if err != nil {
		return failed(err)
	}
	if !projectsetup.IsDir(under(d.MainDir, st.Dir)) {
		return failed(fmt.Errorf("pasta da comparação ausente: %s", st.Dir))
	}
	return s.final(labels, "user")
}

// diagnose pede o julgamento ao COMPARATOR, calcula o ranking em Go e grava os relatórios.
func (s *session) diagnose(feedback string) (*Outcome, error) {
	s.phase(phaseComparison, "")
	if err := s.save(); err != nil {
		return stop(failed(err))
	}
	s.score()
	eligible := s.eligible()
	var comparison Comparison
	quota, invalid := s.askComparator(ComparisonPath, comparisonPrompt(s.st, eligible, feedback), func(content string) (err error) {
		comparison, err = ParseComparison(content, s.st.Weights, eligible)
		return err
	})
	switch {
	case quota != nil:
		s.st.Status = StatusRunning
		return stop(s.paused("comparação", quota.ETA))
	case s.ctx.Err() != nil:
		return stop(s.interrupted())
	case invalid != nil:
		s.st.Status, s.st.Reason = StatusError, invalid.Error()
		if err := errors.Join(s.save(), s.writeReports()); err != nil {
			return stop(failed(err))
		}
		s.record("ABORTED", "resposta inválida do COMPARATOR")
		return stop(failed(fmt.Errorf("o COMPARATOR devolveu uma resposta inválida duas vezes: %w", invalid)))
	}

	for i := range s.st.Alternatives {
		a := &s.st.Alternatives[i]
		if a.Status != AltApproved {
			continue
		}
		for id, score := range comparison.Scores[a.Label] {
			a.Scores[id] = score
		}
		a.Total = Total(s.st.Weights, a.Scores)
	}
	auto := s.st.Mode != "manual"
	s.st.Ranking = Rank(s.st.Weights, s.st.Alternatives, s.set.MinMargin, auto)
	s.st.Winner, s.st.Margin, s.st.Tiebreak = s.st.Ranking.Winner, s.st.Ranking.Margin, s.st.Ranking.Tiebreak
	verdict, warning := ResolveVerdict(comparison, s.st.Ranking, eligible, s.set.AllowCombination)
	s.st.Verdict, s.st.Reason = verdict, comparison.Reason
	if warning != "" {
		s.warn(warning)
	}
	if s.st.Ranking.Tie && !auto {
		s.warn(fmt.Sprintf("empate técnico: diferença de %s pontos entre as duas primeiras", number(s.st.Margin)))
	}
	s.st.Status = StatusAwaiting
	if err := errors.Join(s.save(), s.writeReports()); err != nil {
		return stop(failed(err))
	}
	s.record("COMPARED", fmt.Sprintf("vencedor=%s; margem=%.1f; modo=%s", s.st.Winner, s.st.Margin, s.st.Mode))
	s.phase(phaseComparison, "[COMPARAR] matriz pronta | recomendação: "+strings.Join(verdict.Labels, "+"))
	return nil, nil
}

func (s *session) noWinner() (Outcome, error) {
	s.st.Status, s.st.Verdict = StatusNoWinner, Verdict{Kind: VerdictNone}
	s.st.Ranking, s.st.Winner = Ranking{}, ""
	if err := errors.Join(s.save(), s.writeReports()); err != nil {
		return failed(err)
	}
	s.record("NO_WINNER", "nenhuma alternativa aprovada; modo="+s.st.Mode)
	fmt.Fprint(s.d.Out, string(s.redact([]byte(TerminalSummary(s.st)))))
	return handled(ExitNoWinner), nil
}

// record grava a linha da comparação no runs.csv com os tokens do COMPARATOR ainda não registrados.
func (s *session) record(status, note string) {
	old := telemetry.Compare
	telemetry.Compare = telemetry.CompareTag{ID: s.st.CompareID, Role: RoleCompare}
	defer func() { telemetry.Compare = old }()
	telemetry.RecordRun(s.st.CompareRunID, s.st.Config["MC_STACK_NAME"], orDefault(s.st.Demand, s.st.Dir), s.maxAttempts(), 0, s.tokens, status, note)
	s.tokens = core.TokenStats{}
}
