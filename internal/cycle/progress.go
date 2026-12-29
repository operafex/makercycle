package cycle

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/manualreview"
	"github.com/operafex/makercycle/internal/runlog"
)

// progressPath é o estado em tempo real do ciclo, lido pelo -watch e por assistentes (sem gastar tokens de LLM).
const ProgressPath = ".makercycle/state/PROGRESS.json"

const (
	ProgressRunning = "running"
	ProgressPaused  = "paused"
	ProgressDone    = "done"
	ProgressError   = "error"
)

// exitNoWinner é o código da comparação sem nenhuma alternativa aprovada (compare.ExitNoWinner).
const exitNoWinner = 8

// progressTotalStages é o número de etapas do ciclo exibido em "[E<n>/5]".
const progressTotalStages = 5

// ProgressState é o conteúdo de PROGRESS.json.
type ProgressState struct {
	RunID       string `json:"run_id"`
	Demand      string `json:"demand"`
	Stage       string `json:"stage"`       // ID de telemetria: S1, S2, S3, S4B, S5
	StageLabel  string `json:"stage_label"` // stageSummaryLabel(Stage): "E1 PLAN"...
	Attempt     int    `json:"attempt"`
	MaxAttempts int    `json:"max_attempts"`
	Status      string `json:"status"`
	Outcome     string `json:"outcome,omitempty"` // APPROVE_MERGE, ESCALATE_PLANNER, CHECKPOINT...
	StartedAt   string `json:"started_at"`        // RFC3339
	Elapsed     string `json:"elapsed"`           // formatDurationShort(agora - início)
	TokensIn    int    `json:"tokens_in"`         // acumulado das etapas concluídas
	TokensOut   int    `json:"tokens_out"`
	LogFile     string `json:"log_file"`
	// Preenchidos só numa comparação de alternativas (ver CompareProgress).
	CompareID         string `json:"compare_id,omitempty"`
	Alternative       string `json:"alternative,omitempty"`
	AlternativeIndex  int    `json:"alternative_index,omitempty"`
	AlternativesTotal int    `json:"alternatives_total,omitempty"`
	Phase             string `json:"phase,omitempty"`
}

// CompareProgress identifica o ciclo dentro de uma comparação.
type CompareProgress struct {
	ID, Alternative string
	Index, Total    int
	Phase           string
}

// comparePhaseAlternatives é a fase em que o fim de um ciclo não encerra a comparação.
const comparePhaseAlternatives = "alternativas"

// notifyFunc dispara uma notificação (nil = sem notificações).
type notifyFunc func(title, message string)

type ProgressConfig struct {
	Path                   string
	Lines                  io.Writer        // nil = sem linhas (stdout em TTY)
	Notify                 notifyFunc       // nil = sem notificações
	Now                    func() time.Time // nil = time.Now
	RunID, Demand, LogFile string
	MaxAttempts            int
	Compare                *CompareProgress // nil = ciclo comum
}

// progressReporter mantém o PROGRESS.json e as linhas curtas de transição. Todos os métodos são seguros
// para uso concorrente e no-op num ponteiro nil.
type progressReporter struct {
	mu       sync.Mutex
	cfg      ProgressConfig
	state    ProgressState
	start    time.Time
	finished bool
	err      error
}

func NewProgressReporter(cfg ProgressConfig) *progressReporter {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	start := cfg.Now()
	p := &progressReporter{
		cfg:   cfg,
		start: start,
		state: ProgressState{
			RunID: cfg.RunID, Demand: cfg.Demand, MaxAttempts: cfg.MaxAttempts, Status: ProgressRunning,
			StartedAt: start.Format(time.RFC3339), Elapsed: formatDurationShort(0), LogFile: cfg.LogFile,
		},
	}
	if c := cfg.Compare; c != nil {
		p.state.CompareID, p.state.Alternative, p.state.Phase = c.ID, c.Alternative, c.Phase
		p.state.AlternativeIndex, p.state.AlternativesTotal = c.Index, c.Total
	}
	return p
}

// persist recalcula Elapsed e grava o arquivo. Uma falha fica em Err() e gera um único aviso no log.
// Deve ser chamado com p.mu retido.
func (p *progressReporter) persist() {
	elapsed := p.cfg.Now().Sub(p.start)
	p.state.Elapsed = formatDurationShort(elapsed)
	err := p.write()
	if err != nil && p.err == nil {
		runlog.LogEvent("AVISO: não foi possível gravar %s: %v", p.cfg.Path, err)
	}
	p.err = err
}

func (p *progressReporter) write() error {
	data, err := json.MarshalIndent(p.state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.cfg.Path), 0o755); err != nil {
		return err
	}
	return core.WriteFileAtomic(p.cfg.Path, append(data, '\n'), 0o644)
}

func (p *progressReporter) emit(line string) {
	if p.cfg.Lines != nil {
		if p.state.CompareID != "" && p.state.Phase == comparePhaseAlternatives {
			if rest, ok := strings.CutPrefix(line, "[E"); ok {
				line = "E" + strings.Replace(rest, "]", "", 1)
			}
			line = fmt.Sprintf("[ALT %d/%d %s] %s", p.state.AlternativeIndex, p.state.AlternativesTotal, p.state.Alternative, line)
		}
		fmt.Fprintln(p.cfg.Lines, line)
	}
}

func (p *progressReporter) notify(line string) {
	if p.cfg.Notify == nil {
		return
	}
	_, msg, ok := strings.Cut(line, " ")
	if !ok {
		msg = line
	}
	p.cfg.Notify("MakerCycle", msg)
}

// StageStart marca o início de uma etapa.
func (p *progressReporter) StageStart(stageID string, attempt int) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state.Stage = stageID
	p.state.StageLabel = stageSummaryLabel(stageID)
	p.state.Attempt = attempt
	p.state.Status = ProgressRunning
	p.persist()
	p.emit(progressStartLine(stageID, attempt, p.state.MaxAttempts))
}

// StageDone soma os tokens da etapa concluída, grava e notifica.
func (p *progressReporter) StageDone(stageID string, d time.Duration, stageTokens core.TokenStats) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state.TokensIn += stageTokens.Input
	p.state.TokensOut += stageTokens.Output
	p.persist()
	line := progressDoneLine(stageID, d, stageTokens)
	p.emit(line)
	p.notify(line)
}

// Finish registra o desfecho. Só a primeira chamada vale.
func (p *progressReporter) Finish(status, outcome string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.finished {
		return
	}
	p.finished = true
	p.state.Status = status
	if p.state.CompareID != "" && p.state.Phase == comparePhaseAlternatives && status != ProgressPaused {
		p.state.Status = ProgressRunning // a comparação segue para a próxima alternativa
	}
	p.state.Outcome = outcome
	p.persist()
	line := progressFinishLine(status, outcome, p.cfg.Now().Sub(p.start))
	p.emit(line)
	p.notify(line)
}

// SetPhase troca a fase da comparação, volta o status para running e emite line (se houver).
func (p *progressReporter) SetPhase(phase, line string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state.Phase, p.state.Status, p.state.Outcome = phase, ProgressRunning, ""
	p.persist()
	if line != "" && p.cfg.Lines != nil {
		fmt.Fprintln(p.cfg.Lines, line)
	}
}

// State devolve uma cópia do estado atual (valor zero num reporter nil).
func (p *progressReporter) State() ProgressState {
	if p == nil {
		return ProgressState{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Err devolve a falha da última gravação do PROGRESS.json, se houve.
func (p *progressReporter) Err() error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// progressStageParts separa "E1 PLAN" em ("1", "PLAN"); IDs desconhecidos viram ("?", id).
func progressStageParts(stageID string) (num, name string) {
	label := stageSummaryLabel(stageID)
	code, rest, ok := strings.Cut(label, " ")
	if ok && len(code) > 1 && code[0] == 'E' {
		return code[1:], rest
	}
	return "?", stageID
}

func progressStartLine(stageID string, attempt, maxAttempts int) string {
	num, name := progressStageParts(stageID)
	if attempt > 1 {
		return fmt.Sprintf("[E%s/%d] %s iniciado (tentativa %d/%d)...", num, progressTotalStages, name, attempt, maxAttempts)
	}
	return fmt.Sprintf("[E%s/%d] %s iniciado...", num, progressTotalStages, name)
}

func progressDoneLine(stageID string, d time.Duration, stageTokens core.TokenStats) string {
	est := ""
	if stageTokens.Estimated {
		est = "~"
	}
	return fmt.Sprintf("✓ %s concluído em %s | +%s%s tokens", stageSummaryLabel(stageID), formatDurationShort(d), est, formatTokensShort(stageTokens.Total))
}

func progressFinishLine(status, outcome string, elapsed time.Duration) string {
	symbol := "✗"
	switch status {
	case ProgressDone:
		symbol = "✓"
	case ProgressPaused:
		symbol = "⏸"
	}
	return fmt.Sprintf("%s %s em %s", symbol, outcome, formatDurationShort(elapsed))
}

// progressExitOutcome traduz o código de saída do binário em (status, desfecho).
func ProgressExitOutcome(code int) (status, outcome string) {
	switch code {
	case 0:
		return ProgressDone, "APPROVE_MERGE"
	case 1:
		return ProgressError, "ERRO"
	case ExitSpecRejected:
		return ProgressError, "SPEC_REVISION_REQUIRED"
	case 3:
		return ProgressError, "AMEND_TEST"
	case 4:
		return ProgressError, "ESCALATE_PLANNER"
	case ExitQuota:
		return ProgressPaused, "QUOTA_PAUSED"
	case manualreview.ExitAbort:
		return ProgressError, "ABORTED"
	case exitNoWinner:
		return ProgressError, "NO_WINNER"
	}
	return ProgressError, fmt.Sprintf("EXIT_%d", code)
}

// formatTokensShort abrevia contagens de tokens: 999, 42.1k, 1.5M.
func formatTokensShort(n int) string {
	switch {
	case n < 0:
		return "0"
	case n < 1000:
		return fmt.Sprintf("%d", n)
	case n < 1_000_000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
}

// formatDurationShort formata a duração como MMmSSs (ou HhMMmSSs a partir de 1 h), truncando frações.
func formatDurationShort(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d / time.Second)
	h, m, s := total/3600, total%3600/60, total%60
	if h > 0 {
		return fmt.Sprintf("%dh%02dm%02ds", h, m, s)
	}
	return fmt.Sprintf("%02dm%02ds", m, s)
}

// progressLinesWriter escolhe o destino das linhas de transição: nenhuma com o stdout em TTY
// (spinner e resumo já ocupam a tela), o stderr fora dele (pipe de assistente).
func ProgressLinesWriter(stdoutTTY bool, stderr io.Writer) io.Writer {
	if stdoutTTY {
		return nil
	}
	return stderr
}
