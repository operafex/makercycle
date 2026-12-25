package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 6: monitor local makercycle -watch (Go puro, zero LLM) sobre PROGRESS.json
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: WT-*)
// Referência: docs/references/prd-4-assistant-skill-and-preflight.md (A3; critério 3)
// ---------------------------------------------------------------------------

func sampleProgress(status string) ProgressState {
	return ProgressState{RunID: "20261212-180000", Demand: "docs/demands/2026-12-12-x.md", Stage: "S1", StageLabel: "E1 PLAN",
		Attempt: 1, MaxAttempts: 3, Status: status, StartedAt: progressBase.Format(time.RFC3339), Elapsed: "12m19s",
		TokensIn: 40000, TokensOut: 2100, LogFile: "docs/logs/x.log"}
}

func writeProgressFile(t *testing.T, path string, st ProgressState) {
	t.Helper()
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileAtomic(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// syncBuffer é um bytes.Buffer seguro para leitura concorrente (runWatch escreve numa goroutine).
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// WT-H1/WT-X1: leitura validada do PROGRESS.json.
func TestReadProgress(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "PROGRESS.json")
	writeProgressFile(t, path, sampleProgress(progressRunning))
	st, err := readProgress(path)
	if err != nil || st != sampleProgress(progressRunning) {
		t.Fatalf("readProgress = %+v, %v", st, err)
	}
	if _, err := readProgress(filepath.Join(dir, "nao-existe.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ausente: err = %v; want fs.ErrNotExist", err)
	}
	for name, content := range map[string]string{
		"json inválido":    "{",
		"status estranho":  `{"status":"hackeado"}`,
		"maior que 64 KiB": `{"status":"running","demand":"` + strings.Repeat("a", 70*1024) + `"}`,
	} {
		p := filepath.Join(dir, strings.ReplaceAll(name, " ", "_")+".json")
		testutil.WriteTestFile(t, p, content)
		if _, err := readProgress(p); err == nil {
			t.Errorf("%s: esperado erro", name)
		}
	}
	if _, err := readProgress(dir); err == nil {
		t.Error("diretório: esperado erro")
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link.json")
		if err := os.Symlink(path, link); err == nil {
			if _, err := readProgress(link); err == nil {
				t.Error("symlink: esperado erro (só arquivo regular)")
			}
		}
	}
}

// WT-H2: painel com etapa, tentativa, status, cronômetro vivo (running) e tokens acumulados.
func TestRenderWatchPanelRunning(t *testing.T) {
	out := renderWatchPanel(sampleProgress(progressRunning), progressBase.Add(134*time.Second))
	for _, want := range []string{"MAKERCYCLE -watch", "20261212-180000", "docs/demands/2026-12-12-x.md", "E1 PLAN", "tentativa 1/3",
		"running", "02m14s", "42.1k", "in: 40.0k", "out: 2.1k", "docs/logs/x.log"} {
		if !strings.Contains(out, want) {
			t.Errorf("painel sem %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "12m19s") {
		t.Error("em execução o tempo é vivo (now - started_at), não o elapsed gravado")
	}
}

// WT-E1: fora de execução vale o elapsed gravado e aparece o desfecho.
func TestRenderWatchPanelFinished(t *testing.T) {
	st := sampleProgress(progressDone)
	st.Outcome = "APPROVE_MERGE"
	out := renderWatchPanel(st, progressBase.Add(10*time.Hour))
	if !strings.Contains(out, "12m19s") || !strings.Contains(out, "done") || !strings.Contains(out, "APPROVE_MERGE") {
		t.Errorf("painel final:\n%s", out)
	}
}

// WT-X2: texto do arquivo não injeta sequências de terminal.
func TestRenderWatchPanelSanitizes(t *testing.T) {
	st := sampleProgress(progressRunning)
	st.Demand = "x\x1b[2J\x1b]0;pwn\x07y"
	st.LogFile = "l\rog"
	if out := renderWatchPanel(st, progressBase); strings.ContainsAny(out, "\x1b\x07\r") {
		t.Errorf("painel com caracteres de controle: %q", out)
	}
}

// WT-H3: termina sozinho ao ler um status final (done/error/paused).
func TestRunWatchStopsOnTerminalStatus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "PROGRESS.json")
	writeProgressFile(t, path, sampleProgress(progressDone))
	var out syncBuffer
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := runWatch(ctx, watchConfig{Path: path, Out: &out, Interval: 10 * time.Millisecond, Now: func() time.Time { return progressBase }})
	if err != nil || st.Status != progressDone {
		t.Fatalf("runWatch = %+v, %v; want done", st, err)
	}
	if strings.Count(out.String(), "MAKERCYCLE -watch") != 1 {
		t.Errorf("painel final deve sair uma vez:\n%s", out.String())
	}
}

// WT-H4/WT-E2: espera o arquivo aparecer, acompanha as mudanças e, fora do TTY, só reimprime quando o estado muda.
func TestRunWatchFollowsUntilDone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "PROGRESS.json")
	var out syncBuffer
	write := func(st ProgressState) { // sem t.Fatal fora da goroutine do teste
		b, _ := json.Marshal(st)
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = core.WriteFileAtomic(path, b, 0o644)
	}
	go func() {
		time.Sleep(40 * time.Millisecond)
		write(sampleProgress(progressRunning))
		time.Sleep(120 * time.Millisecond)
		st := sampleProgress(progressRunning)
		st.Stage, st.StageLabel = "S2", "E2 CHALLENGE"
		write(st)
		time.Sleep(120 * time.Millisecond)
		st.Status = progressDone
		write(st)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := runWatch(ctx, watchConfig{Path: path, Out: &out, Interval: 10 * time.Millisecond, Now: time.Now})
	if err != nil || st.Status != progressDone || st.Stage != "S2" {
		t.Fatalf("runWatch = %+v, %v", st, err)
	}
	o := out.String()
	if strings.Count(o, "Aguardando") != 1 {
		t.Errorf("a mensagem de espera deve sair uma vez:\n%s", o)
	}
	if n := strings.Count(o, "MAKERCYCLE -watch"); n != 3 {
		t.Errorf("painéis impressos = %d; want 3 (running E1, running E2, done)\n%s", n, o)
	}
	if strings.Contains(o, "\x1b") {
		t.Error("fora do TTY não pode haver ANSI")
	}
}

// WT-H5: no TTY o painel é redesenhado com limpeza de tela.
func TestRunWatchTTYClearsScreen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "PROGRESS.json")
	writeProgressFile(t, path, sampleProgress(progressError))
	var out syncBuffer
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := runWatch(ctx, watchConfig{Path: path, Out: &out, TTY: true, Interval: 10 * time.Millisecond, Now: time.Now}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "\x1b[H\x1b[2J") {
		t.Errorf("TTY deve limpar a tela antes do painel: %q", out.String())
	}
}

// WT-X3: cancelamento (Ctrl+C) encerra com o erro do contexto.
func TestRunWatchContextCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	var out syncBuffer
	_, err := runWatch(ctx, watchConfig{Path: filepath.Join(t.TempDir(), "nunca.json"), Out: &out, Interval: 10 * time.Millisecond, Now: time.Now})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v; want context.DeadlineExceeded", err)
	}
}

// WT-H6: código de saída do -watch.
func TestWatchExitCode(t *testing.T) {
	for status, want := range map[string]int{progressDone: 0, progressPaused: 0, progressError: 1, progressRunning: 0, "": 0} {
		if got := watchExitCode(ProgressState{Status: status}); got != want {
			t.Errorf("watchExitCode(%q) = %d; want %d", status, got, want)
		}
	}
}
