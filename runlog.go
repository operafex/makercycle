package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/operafex/makercycle/internal/core"
)

func printBanner(title, subtitle string) {
	fmt.Printf("\n==============================================================================\n")
	fmt.Printf(" %s\n %s\n", title, subtitle)
	fmt.Printf("==============================================================================\n")
	logEvent("BANNER: %s | %s", title, strings.ReplaceAll(subtitle, "\n", " / "))
}

func fatal(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintf(os.Stderr, "\n[ERRO FATAL] %s\n", msg)
	logEvent("ERRO FATAL: %s", msg)
	finish(1)
}

var (
	finishMu    sync.Mutex
	interrupted atomic.Bool // SIGINT/SIGTERM numa execução isolada
)

// holdIfInterrupted segura o fluxo principal enquanto o tratamento do sinal encerra o processo, para
// que nenhum agente ou comando seja lançado na main depois que o worktree for fechado.
func holdIfInterrupted() {
	if interrupted.Load() {
		select {}
	}
}

// exitHooks são chamados por finish, na ordem de registro, antes de fechar o log e encerrar o processo.
var exitHooks []func(code int)

// onExit registra um gancho de encerramento (por exemplo, fechar o PROGRESS.json ou o worktree). Quem cria o
// recurso registra o gancho, e finish não precisa conhecer cada um deles.
func onExit(fn func(code int)) { exitHooks = append(exitHooks, fn) }

// runExitHooks executa os ganchos de encerramento na ordem de registro.
func runExitHooks(code int) {
	for _, fn := range exitHooks {
		fn(code)
	}
}

// finish registra o código de saída, informa o caminho do log e encerra o processo.
//
// Antes de sair, roda os ganchos registrados com onExit (PROGRESS.json e worktree, na ordem em que o main os criou).
func finish(code int) {
	finishMu.Lock() // nunca destravado: o sinal e o fluxo principal podem chegar juntos, e o processo termina aqui
	runExitHooks(code)
	if runLog != nil {
		logEvent("Código de saída final: %d", code)
		fmt.Printf("\n[LOG] Registro completo salvo em: %s\n", runLog.Path)
		runLog.Close()
		runLog = nil
	}
	os.Exit(code)
}

func reportTokens(a core.AgentBinding, s core.TokenStats) {
	fmt.Printf("[TOKENS %s - %s] %s\n", a.Label, a.Alias, s.Format())
	logEvent("TOKENS %s - %s: %s", a.Label, a.Alias, s.Format())
}

type RunLog struct {
	mu   sync.Mutex
	f    *os.File
	Path string // caminho de exibição (barras normais)
	Name string // nome do arquivo
}

var runLog *RunLog

// initRunLog cria <docs>/logs/ e o arquivo AAAA-MM-DD_HHMMSS-<suffix>.log desta execução.
func initRunLog(docsDir, suffix string) (*RunLog, error) {
	logsDir := filepath.Join(docsDir, "logs")
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		return nil, err
	}
	name := fmt.Sprintf("%s-%s.log", time.Now().Format("2006-01-02_150405"), suffix)
	path := filepath.Join(logsDir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	return &RunLog{f: f, Path: filepath.ToSlash(path), Name: name}, nil
}

func startRunLog(docsDir, suffix string) {
	l, err := initRunLog(docsDir, suffix)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[AVISO] Não foi possível criar o log de execução: %v\n", err)
		return
	}
	runLog = l
	fmt.Printf("[LOG] Registro completo salvo em: %s\n", l.Path)
}

// ansiRe casa sequências de escape ANSI (cores, cursor, limpeza de linha) emitidas por subprocessos como o npx.
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

func (l *RunLog) write(s string) {
	if l == nil {
		return
	}
	s = ansiRe.ReplaceAllString(s, "")
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.f.WriteString(s)
}

func (l *RunLog) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.f.Sync()
	_ = l.f.Close()
}

func stamp() string { return time.Now().Format("15:04:05") }

// logEvent grava uma linha com timestamp [HH:MM:SS] (no-op se não houver log ativo).
func logEvent(format string, args ...any) {
	runLog.write(fmt.Sprintf("[%s] %s\n", stamp(), fmt.Sprintf(format, args...)))
}

// logBlock grava um bloco delimitado com o conteúdo integral (sem cortes).
func logBlock(title, content string) {
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	runLog.write(fmt.Sprintf("[%s] ----- INÍCIO: %s -----\n%s[%s] ----- FIM: %s -----\n", stamp(), title, content, stamp(), title))
}

func describeBinding(a core.AgentBinding) string {
	return fmt.Sprintf("%s (%s) bin=%q modelo=%q skill=%q args=%q", a.Label, a.Alias, a.Bin, a.Model, a.Skill, a.Args)
}

func buildRunHeader(stack core.StackConfig, agents []core.AgentBinding, task, demandFile string, startStage, maxAttempts int, docsDir string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Data/Hora: %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(&b, "Stack: %s\n", stack.Name)
	fmt.Fprintf(&b, "Comando de testes: %s\nComando de tipos/vet: %s\nComando de linter: %s\n", stack.TestCmd, stack.TypeCmd, stack.LintCmd)
	fmt.Fprintf(&b, "Etapa inicial: %d | Max tentativas: %d | Docs: %s/\n", startStage, maxAttempts, docsDir)
	b.WriteString("Bindings:\n")
	for _, a := range agents {
		fmt.Fprintf(&b, "  - %s\n", describeBinding(a))
	}
	if task == "" {
		task = "(sem demanda)"
	}
	fmt.Fprintf(&b, "Demanda: %s\n", task)
	if demandFile != "" {
		fmt.Fprintf(&b, "Arquivo da demanda: %s\n", demandFile)
	}
	return b.String()
}
