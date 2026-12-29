package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/operafex/makercycle/internal/assets"
	"github.com/operafex/makercycle/internal/compare"
	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/runlog"
	"github.com/operafex/makercycle/internal/telemetry"
)

// ---------------------------------------------------------------------------
// Ciclo filho: o processo lançado pela comparação em cada alternativa e no ciclo final.
// ---------------------------------------------------------------------------

// takeCompareChild lê e remove o contexto do ciclo filho (os agentes não o herdam), aponta a telemetria
// para o workspace principal e devolve o RunID da execução.
func takeCompareChild() (*compare.Child, string) {
	child, err := compare.ChildFromEnv(os.Getenv)
	_ = os.Unsetenv(compare.ChildEnv)
	if err != nil {
		runlog.Fatal("%v", err)
	}
	if child == nil {
		return nil, telemetry.NewRunID()
	}
	telemetry.ResolvePath = func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(child.MainDir, p)
	}
	telemetry.Compare = telemetry.CompareTag{ID: child.CompareID, Alternative: child.Alternative, Role: child.Role}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-signals
		runlog.Interrupted.Store(true)
		runlog.Finish(cycle.ExitInterrupted)
	}()
	return child, child.RunID
}

// childProgress grava o progresso do ciclo filho no workspace principal, identificando a alternativa.
func childProgress(child *compare.Child, cfg cycle.ProgressConfig) cycle.ProgressConfig {
	if child == nil {
		return cfg
	}
	phase := "alternativas"
	if child.Role == compare.RoleFinal {
		phase = "final"
	}
	cfg.Path = filepath.Join(child.MainDir, cycle.ProgressPath)
	cfg.Compare = &cycle.CompareProgress{ID: child.CompareID, Alternative: child.Alternative, Index: child.Index, Total: child.Total, Phase: phase}
	return cfg
}

// applyComparisonDemand leva o texto da alternativa da demanda ao prompt de todos os papéis; chosen é a
// alternativa que o usuário preferiu implementar sozinha, registrada antes na demanda.
func applyComparisonDemand(demandFile string, chosen *compare.Alternative) {
	section := ""
	if chosen != nil {
		section = compare.ChosenSection(*chosen)
	}
	content := section
	if demandFile != "" {
		current, err := core.ReadFile(demandFile)
		switch {
		case err != nil && chosen != nil:
			runlog.Fatal("lendo a demanda %s: %v", demandFile, err)
		case err == nil:
			content = current
			if section != "" {
				content = strings.TrimRight(current, "\n") + "\n" + section
				if err := core.WriteFileAtomic(demandFile, []byte(content), 0o644); err != nil {
					runlog.Fatal("gravando a demanda %s: %v", demandFile, err)
				}
			}
		}
	}
	projectsetup.PromptSuffix = compare.PromptSuffix(content)
}

// ---------------------------------------------------------------------------
// Processo pai: dependências da orquestração.
// ---------------------------------------------------------------------------

type compareCLI struct {
	flags                  *compare.Flags
	input                  compare.Input
	gatekeeper             core.AgentBinding
	jsonMetrics            bool
	authMode               string
	omni                   projectsetup.OmniRouteConfig
	mainDir, docsDir, home string
	reader                 *bufio.Reader
	stack                  core.StackConfig

	busy     atomic.Bool // há um ciclo filho em execução
	progress *compareProgress
}

// requested informa se as flags pedem uma comparação (a detecção automática não conta).
func (c *compareCLI) requested() bool {
	return c.flags.Compare || c.flags.CompareOnly || len(c.flags.Alts) > 0
}

// worktreeDir esconde -worktree-dir da validação do ciclo comum: na comparação ela dispensa -worktree.
func (c *compareCLI) worktreeDir(dir string) string {
	if c.requested() {
		return ""
	}
	return dir
}

func compareChildArgs(worktreeSet, worktree bool) []string {
	args := compare.ForwardArgs(flag.CommandLine)
	if worktreeSet {
		args = append(args, "-worktree="+strconv.FormatBool(worktree))
	}
	return args
}

// run executa uma operação da comparação. Se ela tratou o pedido, o processo termina aqui.
func (c *compareCLI) run(op func(context.Context, compare.Input, compare.Deps) (compare.Outcome, error)) compare.Outcome {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.progress = &compareProgress{mainDir: c.mainDir, lines: cycle.ProgressLinesWriter(core.IsTerminal(os.Stdout), os.Stderr)}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	defer close(done)
	defer signal.Stop(signals)
	go func() {
		select {
		case <-signals:
		case <-done:
			return
		}
		cancel()
		// Sem ciclo filho nem worktree em uso não há o que limpar, e o fluxo pode estar parado numa pergunta.
		if !c.busy.Load() && !c.worktreeInUse() {
			runlog.Interrupted.Store(true)
			c.markInterrupted()
			runlog.Finish(cycle.ExitInterrupted)
		}
	}()

	o, err := op(ctx, c.input, c.deps())
	if err != nil {
		runlog.Fatal("%v", err)
	}
	if o.Handled {
		runlog.Finish(o.Code)
	}
	return o
}

func (c *compareCLI) state() (compare.State, error) {
	return compare.LoadState(filepath.Join(c.mainDir, compare.StatePath))
}

func (c *compareCLI) worktreeInUse() bool {
	st, err := c.state()
	if err != nil || st.Status != compare.StatusRunning {
		return false
	}
	for _, a := range st.Alternatives {
		if a.Worktree != "" && projectsetup.IsDir(a.Worktree) {
			return true
		}
	}
	return false
}

// markInterrupted só mexe no estado que esta execução gravou e que ainda estava em curso.
func (c *compareCLI) markInterrupted() {
	st, err := c.state()
	if err != nil || !c.progress.touched.Load() || st.Status != compare.StatusRunning {
		return
	}
	st.Status, st.Reason = compare.StatusError, "interrompida pelo usuário"
	if err := compare.SaveState(c.mainDir, st, func(b []byte) []byte { return b }); err != nil {
		fmt.Fprintf(os.Stderr, "[AVISO] %v\n", err)
	}
}

func (c *compareCLI) deps() compare.Deps {
	return compare.Deps{
		MainDir: c.mainDir, DocsDir: c.docsDir, Home: c.home, Interactive: core.IsInteractive(os.Stdin), In: c.reader,
		Out: os.Stdout, Err: os.Stderr, Now: time.Now, Getenv: os.Getenv, Environ: os.Environ, NewRunID: telemetry.NewRunID,
		RunCycle: c.runCycle, RunComparator: c.runComparator, AgentsFS: assets.AgentsFS, Stack: c.stack, Progress: c.progress,
	}
}

// runCycle executa este mesmo binário como ciclo filho em r.Dir, sem entrada padrão.
func (c *compareCLI) runCycle(ctx context.Context, r compare.CycleRequest) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 1, err
	}
	cmd := exec.CommandContext(ctx, exe, r.Args...)
	cmd.Dir = r.Dir
	cmd.Env = append(append([]string{}, r.Env...), "PWD="+r.Dir)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second

	c.busy.Store(true)
	defer c.busy.Store(false)
	err = cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() >= 0 {
		return exit.ExitCode(), nil
	}
	if ctx.Err() != nil {
		return cycle.ExitInterrupted, nil
	}
	return 1, err
}

func (c *compareCLI) runComparator(prompt string) compare.Reply {
	binding := compare.ResolveBinding(c.gatekeeper, os.Getenv)
	stage := "SCC"
	if strings.Contains(prompt, "\nMODO: pesos\n") {
		stage = "SCW"
	}
	if binding.Skill != "" {
		prompt += "\nUse a skill " + binding.Skill + "."
	}
	st, err := c.state()
	if err != nil {
		return compare.Reply{Err: err}
	}
	runlog.PrintBanner("COMPARAÇÃO — COMPARATOR", fmt.Sprintf("Modelo: %s (%s)", binding.Model, binding.Bin))
	start := time.Now()
	res := projectsetup.RunAgentStep(binding, prompt, c.jsonMetrics, c.authMode, c.omni)
	telemetry.RecordEvent(st.CompareRunID, stage, binding.Alias, res.Model, 1, res.Stats, time.Since(start).Seconds())
	if res.Quota {
		return compare.Reply{Quota: true, ETA: projectsetup.FormatResetETA(time.Now(), res.ResetIn, res.HasReset), Stats: res.Stats}
	}
	if res.Err == nil {
		runlog.ReportTokens(binding, res.Stats)
	}
	return compare.Reply{Err: res.Err, Stats: res.Stats}
}

// compareProgress é o PROGRESS.json visto pelo processo pai, entre um ciclo filho e outro.
type compareProgress struct {
	mainDir string
	lines   io.Writer // nil = sem linhas
	touched atomic.Bool
}

func (p *compareProgress) path() string { return filepath.Join(p.mainDir, cycle.ProgressPath) }

// SetPhase atualiza a fase preservando o que o último ciclo filho gravou.
func (p *compareProgress) SetPhase(phase, line string) {
	st, err := cycle.ReadProgress(p.path())
	state, stateErr := compare.LoadState(filepath.Join(p.mainDir, compare.StatePath))
	if err != nil || (stateErr == nil && st.CompareID != state.CompareID) {
		st = cycle.ProgressState{StartedAt: time.Now().Format(time.RFC3339)}
	}
	if stateErr == nil {
		st.CompareID, st.AlternativesTotal = state.CompareID, len(state.Alternatives)
	}
	st.Phase, st.Status, st.Outcome = phase, cycle.ProgressRunning, ""
	p.write(st)
	if p.touched.CompareAndSwap(false, true) {
		runlog.OnExit(p.finish)
	}
	if line != "" && p.lines != nil {
		fmt.Fprintln(p.lines, line)
	}
}

// finish registra o desfecho do processo sem imprimir nada.
func (p *compareProgress) finish(code int) {
	st, err := cycle.ReadProgress(p.path())
	if err != nil || st.CompareID == "" {
		return
	}
	st.Status, st.Outcome = cycle.ProgressExitOutcome(code)
	if state, err := compare.LoadState(filepath.Join(p.mainDir, compare.StatePath)); err == nil && code == 0 && state.Status == compare.StatusAwaiting {
		st.Outcome = "AWAITING_DECISION"
	}
	p.write(st)
}

func (p *compareProgress) write(st cycle.ProgressState) {
	data, err := json.MarshalIndent(st, "", "  ")
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(p.path()), 0o755); err == nil {
			err = core.WriteFileAtomic(p.path(), append(data, '\n'), 0o644)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "[AVISO] não foi possível gravar %s: %v\n", p.path(), err)
	}
}
