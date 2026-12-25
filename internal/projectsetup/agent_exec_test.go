package projectsetup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/runlog"
)

func TestSpinnerDoesNotInterfereWithCapture(t *testing.T) {
	var buf bytes.Buffer
	var out string
	core.WithSpinnerTo(&buf, true, "x", func() {
		out, _ = RunShellCommand("echo olá")
	})
	if strings.TrimSpace(out) != "olá" || strings.Contains(out, "\033") {
		t.Errorf("captura contaminada: %q", out)
	}
}

func TestAgentLabelAndHeader(t *testing.T) {
	a := core.AgentBinding{Label: "ETAPA 1", Stage: "PLAN", Alias: "PLANNER", Bin: "claude", Model: "opus", Skill: "superpowers"}
	if got := agentLabel(a); got != "ETAPA 1: PLAN — PLANNER | opus" {
		t.Errorf("label = %q", got)
	}
	h := runlog.BuildRunHeader(core.StackConfig{Name: "Go", TestCmd: "go test ./..."}, []core.AgentBinding{a}, "", "", 1, 3, "docs")
	for _, want := range []string{"Stack: Go", "go test ./...", `modelo="opus"`, `skill="superpowers"`, "Demanda: (sem demanda)"} {
		if !strings.Contains(h, want) {
			t.Errorf("cabeçalho sem %q:\n%s", want, h)
		}
	}
}

func TestRunAgentLogsPromptAndFullResponse(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	l, err := runlog.InitRunLog(dir, "stage3")
	if err != nil {
		t.Fatal(err)
	}
	prev := runlog.Current
	runlog.Current = l
	defer func() { runlog.Current = prev }()

	// "echo" faz o papel do binário do agente: devolve os argumentos (inclui o prompt) como resposta.
	a := core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Bin: "echo", Model: "m1"}
	stats, err := RunAgent(a, "PROMPT-UNICO-123", false)
	l.Close()
	if err != nil || stats.Total <= 0 {
		t.Fatalf("stats=%+v err=%v", stats, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "logs", l.Name))
	got := string(b)
	for _, want := range []string{"PROMPT ENVIADO — ETAPA 3: MAKE — MAKER | m1", "RESPOSTA RECEBIDA", "--model m1 -p PROMPT-UNICO-123", "concluído em"} {
		if !strings.Contains(got, want) {
			t.Errorf("log sem %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\033") {
		t.Error("log com ANSI")
	}
}

func TestAgentLabelUsesEtapa(t *testing.T) {
	a := core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Model: "m"}
	if got := agentLabel(a); got != "ETAPA 3: MAKE — MAKER | m" {
		t.Errorf("label = %q", got)
	}
}
