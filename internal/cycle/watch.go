package cycle

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// progressMaxBytes é o limite de leitura do PROGRESS.json (o arquivo real tem poucas centenas de bytes).
const progressMaxBytes = 64 * 1024

// watchClearScreen move o cursor para o topo e limpa a tela (só usado em TTY).
const watchClearScreen = "\x1b[H\x1b[2J"

type WatchConfig struct {
	Path     string
	Out      io.Writer
	TTY      bool
	Interval time.Duration    // <= 0 → 1s
	Now      func() time.Time // nil → time.Now
}

// readProgress lê e valida o PROGRESS.json: só arquivo regular, até 64 KiB, JSON válido e status conhecido.
func ReadProgress(path string) (ProgressState, error) {
	var st ProgressState
	fi, err := os.Lstat(path)
	if err != nil {
		return st, err
	}
	if !fi.Mode().IsRegular() {
		return st, fmt.Errorf("%s não é um arquivo regular", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return st, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, progressMaxBytes+1))
	if err != nil {
		return st, err
	}
	if len(data) > progressMaxBytes {
		return st, fmt.Errorf("%s excede %d bytes", path, progressMaxBytes)
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return ProgressState{}, fmt.Errorf("%s inválido: %w", path, err)
	}
	switch st.Status {
	case ProgressRunning, ProgressPaused, ProgressDone, ProgressError:
	default:
		return ProgressState{}, fmt.Errorf("%s com status desconhecido: %q", path, st.Status)
	}
	return st, nil
}

// renderWatchPanel monta o painel do -watch. Todo texto vindo do arquivo é higienizado contra injeção de terminal.
func RenderWatchPanel(st ProgressState, now time.Time) string {
	elapsed := sanitizeNotifyText(st.Elapsed)
	if st.Status == ProgressRunning {
		if started, err := time.Parse(time.RFC3339, st.StartedAt); err == nil {
			elapsed = formatDurationShort(now.Sub(started))
		}
	}
	status := sanitizeNotifyText(st.Status)
	if st.Outcome != "" {
		status += " (" + sanitizeNotifyText(st.Outcome) + ")"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "MAKERCYCLE -watch | %s\n", sanitizeNotifyText(st.RunID))
	fmt.Fprintf(&b, "Demanda: %s\n", sanitizeNotifyText(st.Demand))
	if st.CompareID != "" {
		fmt.Fprintf(&b, "Comparação: %s | alternativa %s (%d/%d) | fase %s\n", sanitizeNotifyText(st.CompareID),
			sanitizeNotifyText(st.Alternative), st.AlternativeIndex, st.AlternativesTotal, sanitizeNotifyText(st.Phase))
	}
	fmt.Fprintf(&b, "Etapa:   %s (tentativa %d/%d)\n", sanitizeNotifyText(st.StageLabel), st.Attempt, st.MaxAttempts)
	fmt.Fprintf(&b, "Status:  %s\n", status)
	fmt.Fprintf(&b, "Tempo:   %s\n", elapsed)
	fmt.Fprintf(&b, "Tokens:  %s (in: %s / out: %s)\n", formatTokensShort(st.TokensIn+st.TokensOut),
		formatTokensShort(st.TokensIn), formatTokensShort(st.TokensOut))
	fmt.Fprintf(&b, "Log:     %s\n", sanitizeNotifyText(st.LogFile))
	return b.String()
}

// runWatch acompanha o PROGRESS.json até um status diferente de running ou até o cancelamento do contexto.
// Em TTY redesenha o painel a cada volta; fora dele imprime só quando o estado (sem Elapsed) muda.
func RunWatch(ctx context.Context, cfg WatchConfig) (ProgressState, error) {
	interval := cfg.Interval
	if interval <= 0 {
		interval = time.Second
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	var (
		last, lastKey ProgressState
		waited        bool
		printed       bool
	)
	for {
		st, err := ReadProgress(cfg.Path)
		if err != nil {
			if !waited {
				fmt.Fprintf(cfg.Out, "Aguardando %s...\n", cfg.Path)
				waited = true
			}
		} else {
			last = st
			panel := RenderWatchPanel(st, now())
			if cfg.TTY {
				fmt.Fprint(cfg.Out, watchClearScreen+panel)
			} else if key := withoutElapsed(st); !printed || key != lastKey {
				fmt.Fprint(cfg.Out, panel)
				lastKey, printed = key, true
			}
			if st.Status != ProgressRunning {
				return st, nil
			}
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return last, ctx.Err()
		case <-timer.C:
		}
	}
}

func withoutElapsed(st ProgressState) ProgressState {
	st.Elapsed = ""
	return st
}

// watchExitCode: 1 quando o ciclo terminou em erro; 0 nos demais casos.
func WatchExitCode(st ProgressState) int {
	if st.Status == ProgressError {
		return 1
	}
	return 0
}
